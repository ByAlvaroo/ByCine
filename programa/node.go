package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Varios ordenadores, una sola videoteca.
//
// En el ordenador que comparte se activa «Compartir» y da un código. En el principal se pone su
// dirección y ese código. El principal pide la lista de vídeos y, al reproducir, reenvía la emisión:
// el vídeo lo lee y lo convierte el ordenador donde está. Los usuarios solo hablan con el principal.

const nodeHeader = "X-ByCine-Nodo"
const nodeToken = "nodo" // marca de las reproducciones que pide otro ordenador

func hostName() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "Ordenador"
	}
	return h
}

// ---------- Lado que comparte ----------

type nodeHello struct {
	App     string `json:"app"`
	Name    string `json:"name"`
	Install string `json:"install"`
	Version string `json:"version"`
	Sig     string `json:"sig"` // cambia cuando cambian los vídeos
}

type nodeFolder struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	Kind string `json:"kind"`
	Off  bool   `json:"off"`
}

type nodeFile struct {
	File
	Rel string `json:"rel"`
}

type nodeList struct {
	Folders []nodeFolder `json:"folders"`
	Files   []nodeFile   `json:"files"`
}

func nodeRoute(m *http.ServeMux, pat string, h func(*http.Request) (any, error)) {
	route(m, pat, open, func(w http.ResponseWriter, r *http.Request, _ *Ctx) (any, error) {
		ip, _ := clientIP(r)
		k := "nodo " + ip
		if guardWait(k) > 0 {
			return nil, apiErr{429, "wait", "Demasiados intentos con un código malo. Espera unos minutos."}
		}
		db.RLock()
		code := db.Config.ShareCode
		db.RUnlock()
		got := cleanCode(r.Header.Get(nodeHeader))
		if code == "" {
			return nil, apiErr{403, "off", "Ese ordenador no tiene activado «Compartir»."}
		}
		if subtle.ConstantTimeCompare([]byte(got), []byte(cleanCode(code))) != 1 {
			guardFail(k, 8)
			return nil, apiErr{403, "code", "El código no es correcto."}
		}
		guardOK(k)
		return h(r)
	})
}

func nodeRoutes(m *http.ServeMux) {
	nodeRoute(m, "GET /api/nodo/hola", func(r *http.Request) (any, error) {
		db.RLock()
		defer db.RUnlock()
		var sum uint64
		for _, f := range db.Files {
			if f.Node == "" {
				h := fnv.New64a()
				fmt.Fprint(h, f.ID, f.FolderID, f.Path, f.Size, f.MTime, f.Missing, f.Bad)
				sum += h.Sum64()
			}
		}
		for _, f := range db.Config.Folders {
			if f.Node == "" {
				h := fnv.New64a()
				fmt.Fprint(h, f.ID, f.Name, f.Kind, f.Path)
				sum += h.Sum64()
			}
		}
		return nodeHello{"ByCine", hostName(), db.Config.Install, version, fmt.Sprintf("%x", sum)}, nil
	})
	nodeRoute(m, "GET /api/nodo/archivos", func(r *http.Request) (any, error) {
		db.RLock()
		defer db.RUnlock()
		out := nodeList{Folders: []nodeFolder{}, Files: []nodeFile{}}
		root := map[string]string{}
		for _, f := range db.Config.Folders {
			if f.Node == "" { // solo lo propio: lo de terceros no se vuelve a compartir
				root[f.ID] = f.Path
				out.Folders = append(out.Folders, nodeFolder{ID: f.ID, Name: f.Name, Path: f.Path, Kind: f.Kind})
			}
		}
		for _, f := range db.Files {
			base, ok := root[f.FolderID]
			if !ok || f.Node != "" {
				continue
			}
			rel, err := filepath.Rel(base, f.Path)
			if err != nil {
				continue
			}
			x := nodeFile{File: *f, Rel: filepath.ToSlash(rel)}
			x.Show, x.Path, x.TitleID, x.Keys, x.EpName, x.EpText, x.Still = f.Path, "", "", nil, "", "", ""
			x.Subs = append([]Sub(nil), f.Subs...)
			for i := range x.Subs {
				x.Subs[i].Path = ""
			}
			out.Files = append(out.Files, x)
		}
		return out, nil
	})
	nodeRoute(m, "POST /api/nodo/ver", func(r *http.Request) (any, error) {
		var in struct {
			planOpts
			File string `json:"file"`
		}
		if err := body(r, &in); err != nil {
			return nil, err
		}
		db.RLock()
		f := db.Files[in.File]
		if f == nil || f.Node != "" {
			db.RUnlock()
			return nil, apiErr{404, "none", "Ese vídeo ya no está en ese ordenador."}
		}
		file, title := *f, ""
		if t := db.Titles[f.TitleID]; t != nil {
			title = t.Name
		}
		db.RUnlock()
		p, qs, err := plan(file, in.planOpts)
		if err != nil {
			return nil, err
		}
		p.UserID, p.User, p.Token, p.Title = nodeToken, "Otro ordenador", nodeToken, title
		plays.Lock()
		plays.m[p.ID] = p
		plays.Unlock()
		return nodePlay{p.ID, p.Mode, p.Quality, p.AudioIdx, qs}, nil
	})
	nodeRoute(m, "POST /api/nodo/ver/{id}/sigue", func(r *http.Request) (any, error) {
		var in struct {
			Pos    float64 `json:"pos"`
			Paused bool    `json:"paused"`
		}
		if err := body(r, &in); err != nil {
			return nil, err
		}
		if p := getPlay(r.PathValue("id")); p != nil && p.Token == nodeToken {
			p.Lock()
			p.Used, p.Pos, p.Paused = time.Now(), in.Pos, in.Paused
			p.Unlock()
			if !in.Paused {
				keepAwake()
			}
		}
		return map[string]any{"ok": true}, nil
	})
	nodeRoute(m, "POST /api/nodo/ver/{id}/parar", func(r *http.Request) (any, error) {
		id := r.PathValue("id")
		stopPlays(func(p *Play) bool { return p.ID == id && p.Token == nodeToken })
		return map[string]any{"ok": true}, nil
	})
	m.HandleFunc("GET /api/nodo/imagen/{id}", func(w http.ResponseWriter, r *http.Request) {
		db.RLock()
		code := db.Config.ShareCode
		var f *File
		if x := db.Files[r.PathValue("id")]; x != nil && x.Node == "" {
			cp := *x
			f = &cp
		}
		db.RUnlock()
		if code == "" || subtle.ConstantTimeCompare([]byte(cleanCode(r.Header.Get(nodeHeader))), []byte(cleanCode(code))) != 1 {
			http.Error(w, "", 403)
			return
		}
		if f == nil {
			http.NotFound(w, r)
			return
		}
		p, err := frameShot(f)
		serveImage(w, r, p, err)
	})
}

type nodePlay struct {
	ID       string   `json:"id"`
	Mode     string   `json:"mode"`
	Quality  int      `json:"quality"`
	AudioIdx int      `json:"audioIdx"`
	Choices  []Choice `json:"choices"`
}

const codeLetters = "ABCDEFGHJKMNPQRSTUVWXYZ23456789" // sin las que se confunden

func newCode() string {
	b := []byte{}
	for i := range 12 {
		if i > 0 && i%4 == 0 {
			b = append(b, '-')
		}
		b = append(b, codeLetters[rand.IntN(len(codeLetters))])
	}
	return string(b)
}

func cleanCode(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(codeLetters, r) {
			return r
		}
		return -1
	}, strings.ToUpper(s))
}

func adminShare(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	var in struct {
		On  bool `json:"on"`
		New bool `json:"new"`
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	db.Lock()
	switch {
	case !in.On:
		db.Config.ShareCode = ""
	case in.New || db.Config.ShareCode == "":
		db.Config.ShareCode = newCode()
	}
	db.touchMain()
	db.Unlock()
	if !in.On || in.New { // quien lo estuviera usando se queda fuera
		stopPlays(func(p *Play) bool { return p.Token == nodeToken })
	}
	return map[string]any{"ok": true}, nil
}

// ---------- Lado principal ----------

var nodeTransport = &http.Transport{
	DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSHandshakeTimeout:   10 * time.Second,
	ResponseHeaderTimeout: 75 * time.Second,
	MaxIdleConnsPerHost:   8,
	IdleConnTimeout:       90 * time.Second,
}

// No sigue redirecciones: así el código solo llega a la dirección que puso el administrador.
var nodeCli = &http.Client{Transport: nodeTransport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type nodeState struct {
	Online bool
	Err    string
	Sig    string
	Last   time.Time
	Denied bool // el código ya no vale: no se insiste hasta que se cambie
}

var nodeStates = struct {
	sync.Mutex
	m map[string]nodeState
}{m: map[string]nodeState{}}

func nodeOnline(id string) bool {
	nodeStates.Lock()
	defer nodeStates.Unlock()
	return nodeStates.m[id].Online
}

func nodeDenied(id string) bool {
	nodeStates.Lock()
	defer nodeStates.Unlock()
	return nodeStates.m[id].Denied
}

func setNodeState(id, sig string, err error) (changed bool) {
	nodeStates.Lock()
	defer nodeStates.Unlock()
	old := nodeStates.m[id]
	s := nodeState{Online: err == nil, Sig: old.Sig, Last: old.Last}
	if err != nil {
		s.Err = err.Error()
		var e apiErr
		s.Denied = errors.As(err, &e) && e.Code == "code"
	} else {
		s.Last = time.Now()
		if sig != "" {
			s.Sig = sig
		}
	}
	nodeStates.m[id] = s
	return old.Online != s.Online || old.Sig != s.Sig
}

var errNodeOff = errors.New("Está apagado o sin conexión.")

func nodeCall(n *Node, method, path string, in, out any, wait time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	var b io.Reader
	if in != nil {
		j, _ := json.Marshal(in)
		b = bytes.NewReader(j)
	}
	req, err := http.NewRequestWithContext(ctx, method, n.URL+path, b)
	if err != nil {
		return errors.New("La dirección no es válida.")
	}
	req.Header.Set(nodeHeader, n.Code)
	req.Header.Set("X-ByCine", "1")
	res, err := nodeCli.Do(req)
	if err != nil {
		return errNodeOff
	}
	defer res.Body.Close()
	body := io.LimitReader(res.Body, 256<<20)
	if res.StatusCode != 200 {
		var e struct{ Code, Error string }
		if json.NewDecoder(body).Decode(&e) == nil && e.Error != "" {
			return apiErr{400, e.Code, e.Error}
		}
		if res.StatusCode >= 500 {
			return errNodeOff
		}
		return errors.New("En esa dirección no hay un ByCine 0.2 o posterior.")
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(body).Decode(out); err != nil {
		return errors.New("En esa dirección no hay un ByCine 0.2 o posterior.")
	}
	return nil
}

// nodeURL arregla lo que se escriba: 192.168.1.30, portatil:8420, https://pc.algo.ts.net/...
func nodeURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("Escribe la dirección del otro ordenador.")
	}
	if !strings.Contains(s, "://") {
		if strings.Contains(s, ".ts.net") {
			s = "https://" + s
		} else {
			s = "http://" + s
		}
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" || u.User != nil {
		return "", errors.New("La dirección no es válida. Cópiala del otro ordenador, por ejemplo http://192.168.1.30:8420.")
	}
	if u.Scheme == "http" {
		if a, e := netip.ParseAddr(u.Hostname()); e == nil && !(a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast()) {
			return "", errors.New("Fuera de tu casa hace falta una dirección que empiece por https. Actívala en el otro ordenador, en «Fuera de casa».")
		}
		if u.Port() == "" {
			u.Host = net.JoinHostPort(u.Hostname(), "8420")
		}
	}
	return u.Scheme + "://" + u.Host, nil
}

func adminNode(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	var in Node
	if err := body(r, &in); err != nil {
		return nil, err
	}
	addr, err := nodeURL(in.URL)
	if err != nil {
		return nil, bad("url", err.Error())
	}
	db.RLock()
	if old := db.node(in.ID); old != nil && strings.TrimSpace(in.Code) == "" {
		in.Code = old.Code
	}
	mine := db.Config.Install
	db.RUnlock()
	n := &Node{ID: in.ID, Name: clip(in.Name, 30), URL: addr, Code: cleanCode(in.Code)}
	if n.Code == "" {
		return nil, bad("code", "Escribe el código que sale en el otro ordenador.")
	}
	var hi nodeHello
	if err := nodeCall(n, "GET", "/api/nodo/hola", nil, &hi, 12*time.Second); err != nil {
		if errors.Is(err, errNodeOff) {
			return nil, bad("off", "No contesta nadie en "+addr+". Comprueba que ByCine está abierto en ese ordenador y que su cortafuegos deja pasar las redes privadas.")
		}
		return nil, bad("node", err.Error())
	}
	if hi.App != "ByCine" {
		return nil, bad("node", "En esa dirección no hay un ByCine 0.2 o posterior.")
	}
	if hi.Install == mine {
		return nil, bad("self", "Esa es la dirección de este mismo ordenador.")
	}
	if n.Name == "" {
		n.Name = clip(hi.Name, 30)
	}
	db.Lock()
	for _, x := range db.Config.Nodes {
		if x.ID != in.ID && x.URL == n.URL {
			db.Unlock()
			return nil, bad("dup", "Ese ordenador ya está vinculado.")
		}
	}
	if old := db.node(in.ID); old != nil {
		*old = *n
	} else {
		n.ID = newID(4)
		db.Config.Nodes = append(db.Config.Nodes, n)
	}
	db.event(c.U.Name, devName(&c.D), "vinculó el ordenador "+n.Name, c.IP)
	db.Unlock()
	setNodeState(n.ID, "", nil)
	startScan()
	return map[string]any{"ok": true, "name": n.Name}, nil
}

func adminNodeDel(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	id := r.PathValue("id")
	db.Lock()
	var l []*Node
	for _, n := range db.Config.Nodes {
		if n.ID != id {
			l = append(l, n)
		}
	}
	db.Config.Nodes = l
	dropFolders(func(f *Folder) bool { return f.Node == id })
	db.touchMain()
	db.Unlock()
	pruneTitles()
	stopPlays(func(p *Play) bool { return p.node != nil && p.node.ID == id })
	return map[string]any{"ok": true}, nil
}

// nodesOut es lo que ve el administrador. Con el cerrojo cogido.
func nodesOut() []map[string]any {
	out := []map[string]any{}
	nodeStates.Lock()
	defer nodeStates.Unlock()
	for _, n := range db.Config.Nodes {
		s := nodeStates.m[n.ID]
		files, size := 0, int64(0)
		for _, f := range db.Files {
			if f.Node == n.ID {
				files++
				size += f.Size
			}
		}
		out = append(out, map[string]any{"id": n.ID, "name": n.Name, "url": n.URL, "online": s.Online, "error": s.Err, "last": s.Last, "files": files, "size": size})
	}
	return out
}

// syncNodes pide la lista de vídeos a cada ordenador vinculado y pone al día sus carpetas.
// Devuelve los archivos por carpeta; las de un ordenador apagado no salen.
func syncNodes() map[string][]found {
	db.RLock()
	nodes := []Node{}
	for _, n := range db.Config.Nodes {
		nodes = append(nodes, *n)
	}
	db.RUnlock()
	out := map[string][]found{}
	lists := make([]*nodeList, len(nodes))
	var wg sync.WaitGroup
	for i := range nodes {
		if nodeDenied(nodes[i].ID) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			var l nodeList
			err := nodeCall(&nodes[i], "GET", "/api/nodo/archivos", nil, &l, 90*time.Second)
			setNodeState(nodes[i].ID, "", err)
			if err != nil {
				log.Println("ordenador", nodes[i].Name, err)
				return
			}
			lists[i] = &l
		}()
	}
	wg.Wait()
	db.Lock()
	defer db.Unlock()
	for i, l := range lists {
		n := nodes[i]
		if l == nil || db.node(n.ID) == nil {
			continue
		}
		have := map[string]bool{}
		bases := map[string]string{}
		for _, f := range l.Folders {
			id := n.ID + "-" + clip(f.ID, 20)
			have[id] = true
			out[id] = []found{}
			b := strings.TrimRight(f.Path, `\/`)
			bases[id] = b[strings.LastIndexAny(b, `\/`)+1:]
			var cur *Folder
			for _, x := range db.Config.Folders {
				if x.ID == id {
					cur = x
				}
			}
			if cur == nil {
				cur = &Folder{ID: id, Node: n.ID}
				db.Config.Folders = append(db.Config.Folders, cur)
			}
			name, kind := clip(f.Name, 40)+" ("+n.Name+")", f.Kind
			if kind != "movies" && kind != "shows" && kind != "other" {
				kind = "auto"
			}
			if cur.Kind != "" && cur.Kind != kind { // allí le han cambiado el tipo: se recoloca todo
				for k, x := range db.Files {
					if x.FolderID == id {
						delete(db.Files, k)
					}
				}
			}
			if cur.Name != name || cur.Kind != kind || cur.Path != f.Path {
				cur.Name, cur.Kind, cur.Path = name, kind, clip(f.Path, 400)
				db.touchMain()
			}
		}
		dropFolders(func(f *Folder) bool { return f.Node == n.ID && !have[f.ID] })
		for k := range l.Files {
			f := &l.Files[k]
			id := n.ID + "-" + clip(f.FolderID, 20)
			if !have[id] || f.ID == "" || f.Rel == "" {
				continue
			}
			x := f.File
			x.Node, x.RemoteID, x.KeysDone = n.ID, f.ID, true
			out[id] = append(out[id], found{path: "nodo:" + n.ID + ":" + f.ID, rel: f.Rel, size: f.Size, mtime: f.MTime, base: bases[id], remote: &x})
		}
	}
	return out
}

func getNode(id string) *Node {
	db.RLock()
	defer db.RUnlock()
	if n := db.node(id); n != nil {
		cp := *n
		return &cp
	}
	return nil
}

func nodePlan(f File, o planOpts) (*Play, []Choice, error) {
	n := getNode(f.Node)
	if n == nil {
		return nil, nil, bad("missing", "El ordenador donde estaba este vídeo ya no está vinculado.")
	}
	if f.Bad != "" {
		return nil, nil, bad("bad", "Este vídeo no se puede reproducir: "+f.Bad)
	}
	in := struct {
		planOpts
		File string `json:"file"`
	}{o, f.RemoteID}
	var r nodePlay
	if err := nodeCall(n, "POST", "/api/nodo/ver", in, &r, 25*time.Second); err != nil {
		if errors.Is(err, errNodeOff) {
			if setNodeState(n.ID, "", err) {
				startScan()
			}
			return nil, nil, bad("missing", "El ordenador «"+n.Name+"», donde está este vídeo, está apagado o sin conexión.")
		}
		return nil, nil, err
	}
	return &Play{ID: newID(16), File: f, Mode: r.Mode, Quality: r.Quality, AudioIdx: r.AudioIdx, Remote: o.Remote, Started: time.Now(), Beat: time.Now(), Used: time.Now(), node: n, rid: r.ID}, r.Choices, nil
}

// nodeProxy reenvía el vídeo desde el ordenador donde está. No pasa las cookies de nadie.
func nodeProxy(w http.ResponseWriter, r *http.Request, p *Play, name string) {
	p.Lock()
	n, rid := p.node, p.rid
	p.Unlock()
	if rid == "" {
		http.Error(w, "Reproducción detenida", http.StatusGone)
		return
	}
	to, err := url.Parse(n.URL + "/v/" + url.PathEscape(rid) + "/" + url.PathEscape(name))
	if err != nil {
		http.Error(w, "", http.StatusBadGateway)
		return
	}
	(&httputil.ReverseProxy{
		Transport:     nodeTransport,
		FlushInterval: -1,
		ErrorLog:      log.New(io.Discard, "", 0),
		Rewrite: func(pr *httputil.ProxyRequest) {
			h := http.Header{}
			for _, k := range []string{"Range", "If-Range", "Accept"} {
				if v := pr.In.Header.Get(k); v != "" {
					h.Set(k, v)
				}
			}
			pr.Out.URL, pr.Out.Host, pr.Out.Header = to, to.Host, h
		},
		ModifyResponse: func(res *http.Response) error {
			for _, k := range []string{"Set-Cookie", "Content-Security-Policy", "X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy", "Cache-Control"} {
				res.Header.Del(k)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "El otro ordenador no contesta", http.StatusBadGateway)
		},
	}).ServeHTTP(w, r)
}

func nodeShot(f *File, out string) error {
	n := getNode(f.Node)
	if n == nil {
		return errors.New("sin imagen")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", n.URL+"/api/nodo/imagen/"+url.PathEscape(f.RemoteID), nil)
	if err != nil {
		return err
	}
	req.Header.Set(nodeHeader, n.Code)
	res, err := nodeCli.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 10<<20))
	if err != nil || res.StatusCode != 200 || !bytes.HasPrefix(b, []byte{0xFF, 0xD8}) {
		return errors.New("sin imagen")
	}
	tmp := out + "." + newID(4)
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, out)
}

// ---------- Vigilar discos y ordenadores ----------

// folderHere dice si la carpeta está, y en su disco: otro disco puede haber cogido la misma letra.
func folderHere(f Folder) bool {
	if st, err := os.Stat(f.Path); err != nil || !st.IsDir() {
		return false
	}
	v := volumeID(f.Path)
	return f.Vol == "" || v == "" || v == f.Vol
}

// fixVolumes arregla las carpetas de un disco externo que ha vuelto con otra letra.
func fixVolumes() {
	db.RLock()
	fs := []Folder{}
	for _, f := range db.Config.Folders {
		if f.Node == "" {
			fs = append(fs, *f)
		}
	}
	db.RUnlock()
	for _, f := range fs {
		if folderHere(f) {
			if here := volumeID(f.Path); f.Vol == "" && here != "" {
				setVol(f.ID, here)
			}
			continue
		}
		if f.Vol == "" || len(f.Path) < 3 {
			continue
		}
		found := false
		for _, d := range drives() {
			to := d + f.Path[3:]
			if strings.EqualFold(to, f.Path) || volumeID(d) != f.Vol {
				continue
			}
			if st, err := os.Stat(to); err != nil || !st.IsDir() {
				continue
			}
			log.Println("el disco de", f.Path, "ahora es", to)
			found = true
			db.Lock()
			for _, x := range db.Config.Folders {
				if x.ID == f.ID {
					x.Path = to
				}
			}
			for _, x := range db.Files {
				if x.FolderID == f.ID && len(x.Path) > 3 {
					x.Path = d + x.Path[3:]
					for i := range x.Subs {
						if len(x.Subs[i].Path) > 3 {
							x.Subs[i].Path = d + x.Subs[i].Path[3:]
						}
					}
				}
			}
			db.touchMain()
			db.touchLib()
			db.Unlock()
			break
		}
		if !found { // ¿ha cambiado de disco copiando lo mismo? Si está casi todo, es el nuevo
			db.RLock()
			paths := []string{}
			for _, x := range db.Files {
				if x.FolderID == f.ID {
					paths = append(paths, x.Path)
				}
			}
			db.RUnlock()
			n := 0
			for _, p := range paths {
				if _, err := os.Stat(p); err == nil {
					n++
				}
			}
			if n > 0 && n*2 >= len(paths) {
				setVol(f.ID, volumeID(f.Path))
			}
		}
	}
}

func setVol(folder, vol string) {
	db.Lock()
	defer db.Unlock()
	for _, x := range db.Config.Folders {
		if x.ID == folder && vol != "" {
			x.Vol = vol
			db.touchMain()
		}
	}
}

// watchSources se entera de si se conecta un disco o se enciende otro ordenador, y lo refresca solo.
func watchSources() {
	up := map[string]bool{}
	for {
		time.Sleep(watchEvery)
		db.RLock()
		nodes, folders := []Node{}, []Folder{}
		for _, n := range db.Config.Nodes {
			nodes = append(nodes, *n)
		}
		for _, f := range db.Config.Folders {
			if f.Node == "" {
				folders = append(folders, *f)
			}
		}
		db.RUnlock()
		changed := false
		for i := range nodes {
			if nodeDenied(nodes[i].ID) {
				continue
			}
			var hi nodeHello
			err := nodeCall(&nodes[i], "GET", "/api/nodo/hola", nil, &hi, 12*time.Second)
			if setNodeState(nodes[i].ID, hi.Sig, err) {
				changed = true
			}
		}
		for _, f := range folders {
			ok := folderHere(f)
			old, known := up[f.ID]
			up[f.ID] = ok
			if known && old != ok || !ok && f.Vol != "" && volumeBack(f) {
				changed = true
			}
		}
		if changed {
			startScan()
		}
	}
}

var watchEvery = func() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("BYCINE_VIGILA")); err == nil {
		return d
	}
	return 40 * time.Second
}()

func volumeBack(f Folder) bool {
	for _, d := range drives() {
		if volumeID(d) == f.Vol && len(f.Path) > 3 && !strings.EqualFold(d, f.Path[:3]) {
			return true
		}
	}
	return false
}
