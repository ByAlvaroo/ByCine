package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Play es una reproducción en marcha: un usuario viendo un archivo en un dispositivo.
type Play struct {
	sync.Mutex
	ID       string
	UserID   string
	User     string
	DeviceID string
	Token    string
	File     File
	Title    string
	Sub      string
	Mode     string // direct | copy | convert
	Quality  int    // altura; 0 = original
	AudioIdx int
	Remote   bool
	Started  time.Time
	Beat     time.Time // última señal del reproductor
	Used     time.Time
	Pos      float64
	Paused   bool
	Killed   string

	cuts []float64
	dir  string
	proc *segProc
	runs int
	node *Node     // el vídeo lo emite otro ordenador y este solo lo reenvía
	rid  string    // identificador de la reproducción en ese ordenador
	told time.Time // última vez que se le avisó de que se sigue viendo
	soft bool      // la gráfica ha fallado: se convierte con el procesador
}

type segProc struct {
	dir    string // carpeta propia, para no chocar con la conversión anterior
	from   int
	ready  map[int]bool
	last   int
	done   bool
	err    string
	cancel context.CancelFunc
	wake   chan struct{} // se cierra y se renueva con cada trozo terminado
}

var plays = struct {
	sync.Mutex
	m map[string]*Play
}{m: map[string]*Play{}}

const liveFor = 45 * time.Second // sin señales más tiempo, la pantalla se da por libre

func (p *Play) live() bool {
	return p.Killed == "" && (time.Since(p.Beat) < liveFor || time.Since(p.Used) < 20*time.Second)
}

func stopPlays(match func(*Play) bool) {
	plays.Lock()
	var l []*Play
	for id, p := range plays.m {
		if match(p) {
			l = append(l, p)
			delete(plays.m, id)
		}
	}
	plays.Unlock()
	for _, p := range l {
		p.close()
	}
}

func (p *Play) close() {
	p.Lock()
	if p.proc != nil {
		p.proc.cancel()
		p.proc = nil
	}
	d := p.dir
	p.dir = ""
	n, rid := p.node, p.rid
	p.rid = ""
	p.Unlock()
	if n != nil && rid != "" {
		go nodeCall(n, "POST", "/api/nodo/ver/"+rid+"/parar", struct{}{}, nil, 6*time.Second)
	}
	if d != "" {
		go func() {
			time.Sleep(500 * time.Millisecond)
			os.RemoveAll(d)
		}()
	}
}

func getPlay(id string) *Play {
	plays.Lock()
	defer plays.Unlock()
	return plays.m[id]
}

// playJanitor para lo que ya no se usa y evita que el PC se duerma mientras alguien ve algo.
func playJanitor() {
	for range time.Tick(15 * time.Second) {
		awake := false
		stopPlays(func(p *Play) bool { p.Lock(); defer p.Unlock(); return time.Since(p.Used) > 4*time.Hour && !p.live() })
		plays.Lock()
		for _, p := range plays.m {
			p.Lock()
			if p.live() && !p.Paused {
				awake = true
			}
			if p.proc != nil && !p.live() && time.Since(p.Used) > 90*time.Second {
				p.proc.cancel()
				p.proc = nil
			}
			p.Unlock()
		}
		plays.Unlock()
		if awake {
			keepAwake()
		}
	}
}

// ---------- Decidir cómo se emite ----------

func resOf(v *Video) int {
	switch {
	case v.W >= 3000 || v.H >= 1800:
		return 2160
	case v.W >= 1700 || v.H >= 1000:
		return 1080
	case v.W >= 1200 || v.H >= 700:
		return 720
	default:
		return max(v.H, 240)
	}
}

type Choice struct {
	Value int    `json:"value"`
	Label string `json:"label"`
}

func canCopy(f *File) bool { return f.Video.Codec == "h264" && okPix(f.Video) && len(f.Keys) > 0 }

func canDirect(f *File, caps map[string]bool) bool {
	v := f.Video
	if v.Inter {
		return false
	}
	mp4 := strings.Contains(f.Format, "mp4")
	webm := strings.EqualFold(filepath.Ext(f.Path), ".webm")
	aud := true
	if len(f.Audio) > 0 {
		switch f.Audio[0].Codec {
		case "aac", "mp3":
			aud = mp4
		case "opus", "vorbis":
			aud = webm
		default:
			aud = false
		}
	}
	if !aud {
		return false
	}
	switch v.Codec {
	case "h264":
		return mp4 && okPix(v)
	case "hevc":
		return mp4 && v.Tag == "hvc1" && caps["hevc"]
	case "av1":
		return (mp4 || webm) && caps["av1"]
	case "vp9", "vp8":
		return webm && caps["vp9"]
	}
	return false
}

func qualities(f *File, maxQ int, caps map[string]bool) []Choice {
	r := resOf(f.Video)
	var out []Choice
	if (canCopy(f) || canDirect(f, caps)) && (maxQ == 0 || min(r, 1080) <= maxQ) {
		out = append(out, Choice{0, "Original"})
	}
	for _, q := range []int{1080, 720, 480} {
		if maxQ > 0 && q > maxQ || q > r {
			continue
		}
		if q == r && len(out) > 0 && f.Bitrate < int64(bitrates[q])*1300 { // no ganaría nada
			continue
		}
		out = append(out, Choice{q, fmt.Sprintf("%dp", q)})
	}
	if len(out) == 0 {
		out = append(out, Choice{480, "480p"})
	}
	return out
}

func pickAudio(f *File, want int, pref string) int {
	if len(f.Audio) == 0 {
		return -1
	}
	if want >= 0 && want < len(f.Audio) {
		return want
	}
	best, score := 0, -1
	for i, a := range f.Audio {
		s := 0
		if pref != "" && a.Lang == pref {
			s += 4
		} else if pref == "es" && a.Lang == "es-419" {
			s += 2
		}
		if a.Default {
			s++
		}
		if t := strings.ToLower(a.Title); strings.Contains(t, "coment") || strings.Contains(t, "comment") || strings.Contains(t, "descri") {
			s -= 5
		}
		if s > score {
			best, score = i, s
		}
	}
	return best
}

// planOpts es lo que hay que saber para decidir cómo emitir un archivo.
type planOpts struct {
	Audio     int             `json:"audio"`
	Quality   int             `json:"quality"`
	Caps      map[string]bool `json:"caps"`
	MaxQ      int             `json:"maxQ"`
	Remote    bool            `json:"remote"`
	RemoteQ   int             `json:"remoteQ"`
	AudioPref string          `json:"audioPref"`
}

// plan prepara la reproducción de un archivo de este ordenador, sin mirar quién la pide.
func plan(f File, o planOpts) (*Play, []Choice, error) {
	if f.Missing {
		db.RLock()
		defer db.RUnlock()
		return nil, nil, bad("missing", db.whyMissing(&f))
	}
	if _, err := os.Stat(f.Path); err != nil {
		return nil, nil, bad("missing", "Este vídeo ya no está en su carpeta.")
	}
	if f.Bad != "" || f.Video == nil {
		return nil, nil, bad("bad", "Este vídeo no se puede reproducir: "+f.Bad)
	}
	qs := qualities(&f, o.MaxQ, o.Caps)
	q := -1
	if o.Quality >= 0 {
		for _, x := range qs {
			if x.Value == o.Quality {
				q = o.Quality
			}
		}
	}
	if q < 0 { // automática: la mejor en casa, la que diga el administrador fuera
		q = qs[0].Value
		if rq := o.RemoteQ; o.Remote && rq > 0 && (q == 0 && resOf(f.Video) > rq || q > rq) {
			for _, x := range qs {
				if x.Value > 0 && x.Value <= rq {
					q = x.Value
					break
				}
			}
		}
	}
	ai := pickAudio(&f, o.Audio, o.AudioPref)
	p := &Play{ID: newID(16), File: f, Quality: q, AudioIdx: ai, Remote: o.Remote, Started: time.Now(), Beat: time.Now(), Used: time.Now()}
	switch {
	case q == 0 && canDirect(&f, o.Caps) && ai <= 0:
		p.Mode = "direct"
	case q == 0 && canCopy(&f):
		p.Mode = "copy"
		p.cuts = f.Keys
	default:
		p.Mode = "convert"
		if q == 0 {
			p.Quality = min(1080, resOf(f.Video))
		}
		if encoder.Name == "" {
			return nil, nil, bad("tools", "Este vídeo hay que convertirlo y falta FFmpeg en el ordenador.")
		}
		step := math.Max(segLen, f.Duration/2000)
		for x := 0.0; x < f.Duration-0.1; x += step {
			p.cuts = append(p.cuts, x)
		}
	}
	if p.Mode != "direct" {
		if ffmpegBin == "" {
			return nil, nil, bad("tools", "Falta FFmpeg en el ordenador.")
		}
		d, err := os.MkdirTemp("", "bycine-")
		if err != nil {
			return nil, nil, err
		}
		p.dir = d
	}
	return p, qs, nil
}

func startPlay(c *Ctx, f File, t Title, audio, quality int, caps map[string]bool) (*Play, []Choice, error) {
	o := planOpts{Audio: audio, Quality: quality, Caps: caps, Remote: c.Remote, AudioPref: c.U.AudioPref}
	if !c.U.Admin {
		o.MaxQ = c.U.Limits.MaxQuality
	}
	db.RLock()
	o.RemoteQ = db.Config.RemoteQuality
	db.RUnlock()
	var p *Play
	var qs []Choice
	var err error
	if f.Node != "" {
		p, qs, err = nodePlan(f, o)
	} else {
		p, qs, err = plan(f, o)
	}
	if err != nil {
		return nil, nil, err
	}
	p.UserID, p.User, p.DeviceID, p.Token, p.Title = c.U.ID, c.U.Name, c.D.ID, c.Token, t.Name
	if t.Kind == "show" {
		p.Sub = fmt.Sprintf("%dx%02d", f.Season, f.Episode)
	}

	plays.Lock()
	defer plays.Unlock()
	n := 0
	var old []*Play
	for id, x := range plays.m {
		if x.UserID != c.U.ID {
			continue
		}
		if x.DeviceID == c.D.ID && x.Token == c.Token { // el mismo dispositivo cambia de vídeo
			old = append(old, x)
			delete(plays.m, id)
			continue
		}
		x.Lock()
		if x.live() {
			n++
		}
		x.Unlock()
	}
	for _, x := range old {
		go x.close()
	}
	if m := c.U.Limits.MaxScreens; m > 0 && n >= m && !c.U.Admin {
		go p.close()
		s := "Ya hay una pantalla usando esta cuenta."
		if m > 1 {
			s = fmt.Sprintf("Ya hay %d pantallas usando esta cuenta.", n)
		}
		return nil, nil, apiErr{403, "screens", s + " Para el vídeo en la otra y vuelve a intentarlo."}
	}
	plays.m[p.ID] = p
	return p, qs, nil
}

// ---------- Emisión por trozos (HLS) ----------

func (p *Play) segEnd(n int) float64 {
	if n+1 < len(p.cuts) {
		return p.cuts[n+1]
	}
	return p.File.Duration
}

func (p *Play) playlist() string {
	var b strings.Builder
	m := 0.0
	for i := range p.cuts {
		m = math.Max(m, p.segEnd(i)-p.cuts[i])
	}
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n", int(math.Ceil(m)))
	for i := range p.cuts {
		fmt.Fprintf(&b, "#EXTINF:%.6f,\n%d.ts\n", math.Max(0.01, p.segEnd(i)-p.cuts[i]), i)
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.String()
}

var bitrates = map[int]int{1080: 8000, 720: 4000, 480: 1800}

func (p *Play) args(n int, dir string) []string {
	f, v := &p.File, p.File.Video
	at := p.cuts[n]
	enc := encoder
	if p.soft {
		enc = softEncoder
	}
	a := []string{"-hide_banner", "-v", "error", "-nostdin", "-readrate", "4", "-readrate_initial_burst", "90"}
	if p.Mode == "convert" {
		a = append(a, enc.HW...)
	}
	if at > 0 {
		s := at
		if p.Mode == "copy" {
			s += 0.02 // un pelín después del corte, para no caer en el fotograma clave anterior
		}
		a = append(a, "-ss", fmt.Sprintf("%.3f", s))
	}
	a = append(a, "-copyts", "-i", f.Path, "-map", fmt.Sprintf("0:%d", v.Index))
	if p.AudioIdx >= 0 {
		a = append(a, "-map", fmt.Sprintf("0:%d", f.Audio[p.AudioIdx].Index))
	}
	a = append(a, "-sn", "-dn", "-map_metadata", "-1", "-map_chapters", "-1")
	seg := []string{"-f", "segment", "-segment_format", "mpegts", "-segment_time_delta", "0.03", "-segment_start_number", strconv.Itoa(n), "-segment_list", "pipe:1", "-segment_list_type", "flat"}
	if p.Mode == "copy" {
		a = append(a, "-c:v", "copy", "-copypriorss", "1")
		var ts []string
		for _, x := range p.cuts[n+1:] {
			ts = append(ts, strconv.FormatFloat(math.Round((x-at)*1000)/1000, 'f', -1, 64))
		}
		if len(ts) == 0 {
			ts = []string{"999999"}
		}
		seg = append(seg, "-segment_times", strings.Join(ts, ","))
	} else {
		h := p.Quality
		step := p.File.Duration
		if len(p.cuts) > 1 {
			step = p.cuts[1]
		}
		var vf []string
		if v.Inter {
			vf = append(vf, "bwdif=mode=send_frame")
		}
		vf = append(vf, fmt.Sprintf("scale=w='min(iw,%d)':h='min(ih,%d)':force_original_aspect_ratio=decrease:force_divisible_by=2", int(math.Round(float64(h)*16/9)), h))
		if v.HDR { // de HDR a color normal; si no, se ve lavado
			vf = append(vf, "zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv")
		}
		vf = append(vf, "format=yuv420p")
		br := bitrates[h]
		if br == 0 {
			br = 1500
		}
		if s := int(f.Bitrate / 1000); s > 300 && v.Codec == "h264" {
			br = min(br, s)
		}
		a = append(a, "-vf", strings.Join(vf, ","), "-c:v", enc.Name)
		a = append(a, enc.Args...)
		a = append(a, "-profile:v", "high", "-b:v", fmt.Sprintf("%dk", br), "-maxrate", fmt.Sprintf("%dk", br*3/2), "-bufsize", fmt.Sprintf("%dk", br*2),
			"-force_key_frames", fmt.Sprintf("expr:gte(t,n_forced*%g)", step))
		seg = append(seg, "-segment_time", fmt.Sprintf("%g", step))
	}
	a = append(a, "-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", "192k", "-af", "aresample=async=1000", "-max_muxing_queue_size", "4096")
	return append(append(a, seg...), filepath.Join(dir, "%d.ts"))
}

// launch arranca FFmpeg desde el trozo n. Con p bloqueado.
func (p *Play) launch(n int) {
	if p.proc != nil {
		p.proc.cancel()
		old := p.proc.dir
		time.AfterFunc(3*time.Second, func() { os.RemoveAll(old) })
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.runs++
	dir := filepath.Join(p.dir, strconv.Itoa(p.runs))
	os.MkdirAll(dir, 0o700)
	s := &segProc{dir: dir, from: n, last: n - 1, ready: map[int]bool{}, cancel: cancel, wake: make(chan struct{})}
	p.proc = s
	args := p.args(n, dir)
	go func() {
		defer cancel()
		c := exec.CommandContext(ctx, ffmpegBin, args...)
		quiet(c)
		var errb strings.Builder
		c.Stderr = &errb
		out, err := c.StdoutPipe()
		if err == nil {
			err = c.Start()
		}
		if err == nil {
			sc := bufio.NewScanner(out)
			for sc.Scan() {
				b := strings.TrimSuffix(filepath.Base(strings.TrimSpace(sc.Text())), ".ts")
				k, e := strconv.Atoi(b)
				if e != nil {
					continue
				}
				p.Lock()
				s.ready[k], s.last = true, k
				close(s.wake)
				s.wake = make(chan struct{})
				p.Unlock()
			}
			err = c.Wait()
		}
		p.Lock()
		s.done = true
		if err != nil && ctx.Err() == nil {
			s.err = strings.TrimSpace(errb.String())
			if s.err == "" {
				s.err = err.Error()
			}
			log.Printf("FFmpeg falló con %s: %s", p.File.Path, s.err)
		}
		close(s.wake)
		s.wake = make(chan struct{})
		p.Unlock()
	}()
}

func (p *Play) segment(ctx context.Context, n int) (string, error) {
	if n < 0 || n >= len(p.cuts) {
		return "", os.ErrNotExist
	}
	limit := time.After(60 * time.Second)
	p.Lock()
	fails := 0
	for {
		if p.dir == "" || p.Killed != "" {
			p.Unlock()
			return "", errors.New("la reproducción ha terminado")
		}
		p.Used = time.Now()
		s := p.proc
		if s != nil && s.ready[n] {
			path := filepath.Join(s.dir, strconv.Itoa(n)+".ts")
			if _, err := os.Stat(path); err == nil {
				p.clean(n)
				p.Unlock()
				return path, nil
			}
			delete(s.ready, n)
		}
		switch {
		case s == nil, n < s.from, n > s.last+2, n <= s.last: // ha saltado a otro punto
			p.launch(n)
		case s.done:
			if s.err == "" && n == s.last+1 && n == len(p.cuts)-1 { // el último trozo puede quedar vacío
				p.Unlock()
				return "", os.ErrNotExist
			}
			if fails++; s.err != "" && p.Mode == "convert" && !p.soft && encoder.Name != "libx264" {
				log.Println("la gráfica no ha podido; sigo con el procesador")
				p.soft = true
			} else if fails > 2 {
				p.Unlock()
				return "", errors.New("no se puede convertir este trozo")
			}
			p.launch(n)
		}
		wake := p.proc.wake
		p.Unlock()
		select {
		case <-wake:
		case <-ctx.Done():
			return "", ctx.Err()
		case <-limit:
			return "", errors.New("el ordenador tarda demasiado en preparar el vídeo")
		}
		p.Lock()
	}
}

// clean borra lo ya visto para no llenar el disco. Con p bloqueado.
func (p *Play) clean(n int) {
	keep := n - 25
	var ks []int
	for k := range p.proc.ready {
		if k < keep {
			ks = append(ks, k)
		}
	}
	sort.Ints(ks)
	for _, k := range ks {
		if os.Remove(filepath.Join(p.proc.dir, strconv.Itoa(k)+".ts")) == nil {
			delete(p.proc.ready, k)
		}
	}
}

// ---------- Rutas /v/ ----------
// La dirección lleva un código imposible de adivinar que solo dura lo que dura la reproducción;
// así también funciona al enviar el vídeo a una tele con AirPlay.

func handleMedia(w http.ResponseWriter, r *http.Request) {
	p := getPlay(r.PathValue("id"))
	if p == nil {
		http.Error(w, "Esta reproducción ya no existe", http.StatusGone)
		return
	}
	db.RLock()
	alive := db.Sessions[p.Token] != nil || p.Token == nodeToken
	db.RUnlock()
	p.Lock()
	killed := p.Killed
	p.Used = time.Now()
	p.Unlock()
	if killed != "" || !alive {
		http.Error(w, "Reproducción detenida", http.StatusGone)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	name := r.PathValue("name")
	if p.node != nil {
		nodeProxy(w, r, p, name)
		return
	}
	switch {
	case name == "video" && p.Mode == "direct":
		f, err := os.Open(p.File.Path)
		if err != nil {
			http.Error(w, "El vídeo no está disponible", 404)
			return
		}
		defer f.Close()
		st, _ := f.Stat()
		ct := "video/mp4"
		if strings.EqualFold(filepath.Ext(p.File.Path), ".webm") {
			ct = "video/webm"
		}
		w.Header().Set("Content-Type", ct)
		http.ServeContent(w, r, "", st.ModTime(), f)
	case name == "lista.m3u8" && p.Mode != "direct":
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Write([]byte(p.playlist()))
	case strings.HasSuffix(name, ".ts") && p.Mode != "direct":
		n, err := strconv.Atoi(strings.TrimSuffix(name, ".ts"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		path, err := p.segment(r.Context(), n)
		if err != nil {
			code := http.StatusInternalServerError
			if errors.Is(err, os.ErrNotExist) {
				code = 404
			}
			http.Error(w, err.Error(), code)
			return
		}
		f, err := os.Open(path)
		if err != nil {
			http.Error(w, "Trozo no disponible", 500)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "video/mp2t")
		http.ServeContent(w, r, "", time.Time{}, f)
	case strings.HasSuffix(name, ".vtt"):
		i, err := strconv.Atoi(strings.TrimSuffix(name, ".vtt"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		path, err := subVTT(&p.File, i)
		if err != nil {
			log.Println(err)
			http.Error(w, "No se pudieron sacar esos subtítulos", 500)
			return
		}
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		http.ServeFile(w, r, path)
	default:
		http.NotFound(w, r)
	}
}
