package main

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Acceso desde fuera de casa con Tailscale Funnel: da una dirección https fija que apunta
// a este programa, sin abrir puertos en el router y sin que los demás instalen nada.

type TailState struct {
	Installed bool   `json:"installed"`
	Logged    bool   `json:"logged"`
	On        bool   `json:"on"`
	URL       string `json:"url"`
	Approve   string `json:"approve,omitempty"` // página de Tailscale donde hay que dar permiso
	Msg       string `json:"msg,omitempty"`
}

func tailBin() string {
	if runtime.GOOS == "windows" {
		for _, e := range []string{"ProgramFiles", "ProgramW6432"} {
			p := filepath.Join(os.Getenv(e), "Tailscale", "tailscale.exe")
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	p, _ := exec.LookPath("tailscale")
	return p
}

func tailRun(wait time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	c := exec.CommandContext(ctx, tailBin(), args...)
	c.WaitDelay = time.Second
	quiet(c)
	b, err := c.CombinedOutput()
	return string(b), err
}

func tailState() TailState {
	var s TailState
	if tailBin() == "" {
		return s
	}
	s.Installed = true
	out, err := tailRun(8*time.Second, "status", "--json")
	var st struct {
		BackendState string
		Self         struct{ DNSName string }
	}
	if i := strings.Index(out, "{"); i >= 0 {
		json.Unmarshal([]byte(out[i:]), &st)
	}
	if err != nil && st.BackendState == "" {
		s.Msg = "Tailscale no responde. Ábrelo y vuelve a intentarlo."
		return s
	}
	s.Logged = st.BackendState == "Running"
	host := strings.TrimSuffix(st.Self.DNSName, ".")
	if !s.Logged || host == "" {
		return s
	}
	s.URL = "https://" + host
	out, _ = tailRun(8*time.Second, "funnel", "status", "--json")
	var fs struct {
		Web map[string]struct {
			Handlers map[string]struct{ Proxy string }
		}
		AllowFunnel map[string]bool
	}
	if i := strings.Index(out, "{"); i >= 0 {
		json.Unmarshal([]byte(out[i:]), &fs)
	}
	for k, on := range fs.AllowFunnel {
		if on && strings.HasSuffix(k, ":443") && strings.HasSuffix(strings.TrimSuffix(fs.Web[k].Handlers["/"].Proxy, "/"), ":"+strconv.Itoa(port)) {
			s.On = true
		}
	}
	return s
}

var reTailURL = regexp.MustCompile(`https://login\.tailscale\.com/\S+`)

// tailEnable activa Funnel. La primera vez Tailscale enseña una dirección para dar permiso y se
// queda esperando, así que en cuanto aparece se corta y se le muestra al administrador.
func tailEnable() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, tailBin(), "funnel", "--bg", "--yes", strconv.Itoa(port))
	c.WaitDelay = time.Second
	quiet(c)
	var buf safeBuf
	c.Stdout, c.Stderr = &buf, &buf
	if err := c.Start(); err != nil {
		return "", err
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	for {
		select {
		case err := <-done:
			return buf.String(), err
		case <-time.After(300 * time.Millisecond):
			if reTailURL.MatchString(buf.String()) {
				cancel()
				<-done
				return buf.String(), nil
			}
		}
	}
}

type safeBuf struct {
	sync.Mutex
	b strings.Builder
}

func (s *safeBuf) Write(p []byte) (int, error) { s.Lock(); defer s.Unlock(); return s.b.Write(p) }
func (s *safeBuf) String() string              { s.Lock(); defer s.Unlock(); return s.b.String() }

func tailSet(on bool) (any, error) {
	s := tailState()
	if !s.Installed || !s.Logged {
		return s, nil
	}
	if !on {
		out, err := tailRun(15*time.Second, "funnel", "--https=443", "off")
		s = tailState()
		if err != nil && s.On {
			s.Msg = strings.TrimSpace(out)
		}
		return s, nil
	}
	out, err := tailEnable()
	s = tailState()
	if !s.On {
		if u := reTailURL.FindString(out); u != "" {
			s.Approve = u
		} else if err != nil {
			s.Msg = strings.TrimSpace(out)
		}
	}
	return s, nil
}

// localURLs son las direcciones para entrar desde la WiFi de casa.
func localURLs() []string {
	type ip struct {
		s    string
		rank int
	}
	var l []ip
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		low := strings.ToLower(i.Name)
		virtual := strings.Contains(low, "vethernet") || strings.Contains(low, "virtual") || strings.Contains(low, "vmware") || strings.Contains(low, "docker") || strings.Contains(low, "tailscale") || strings.Contains(low, "wsl")
		as, _ := i.Addrs()
		for _, a := range as {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || !n.IP.IsPrivate() {
				continue
			}
			r := 0
			if virtual {
				r = 9
			}
			if !strings.HasPrefix(n.IP.String(), "192.168.") {
				r++
			}
			l = append(l, ip{n.IP.String(), r})
		}
	}
	sort.SliceStable(l, func(i, j int) bool { return l[i].rank < l[j].rank })
	out := []string{}
	for _, x := range l {
		if x.rank < 9 || len(out) == 0 {
			out = append(out, "http://"+x.s+":"+strconv.Itoa(port))
		}
	}
	return out
}
