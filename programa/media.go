package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

var ffmpegBin, ffprobeBin string

type Encoder struct {
	Name  string   // h264_nvenc...
	Label string   // para el panel
	Args  []string // ajustes propios
	HW    []string // descodificación por hardware
}

var encoder Encoder
var softEncoder = Encoder{"libx264", "Procesador", []string{"-preset", "veryfast", "-forced-idr", "1"}, nil}

func findTools() {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	exe, _ := os.Executable()
	look := func(n string) string {
		for _, d := range []string{filepath.Join(filepath.Dir(exe), "ffmpeg"), filepath.Dir(exe)} {
			p := filepath.Join(d, n+ext)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
		return ""
	}
	ffmpegBin, ffprobeBin = look("ffmpeg"), look("ffprobe")
}

// pickEncoder prueba de verdad cada codificador y se queda con el primero que funcione.
func pickEncoder() {
	if ffmpegBin == "" {
		return
	}
	for _, e := range []Encoder{
		{"h264_nvenc", "Gráfica NVIDIA", []string{"-preset", "p4", "-rc", "vbr", "-forced-idr", "1"}, []string{"-hwaccel", "cuda"}},
		{"h264_qsv", "Gráfica Intel", []string{"-preset", "veryfast", "-forced_idr", "1"}, nil},
		{"h264_amf", "Gráfica AMD", []string{"-forced_idr", "1"}, nil},
		softEncoder,
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		a := []string{"-v", "error", "-nostdin", "-f", "lavfi", "-i", "color=c=black:s=640x360:r=24:d=0.5", "-pix_fmt", "yuv420p", "-c:v", e.Name}
		a = append(append(a, e.Args...), "-b:v", "1M", "-f", "null", "-")
		c := exec.CommandContext(ctx, ffmpegBin, a...)
		quiet(c)
		err := c.Run()
		cancel()
		if err == nil || os.Getenv("BYCINE_CODIFICADOR") == e.Name { // la variable es solo para pruebas
			encoder = e
			log.Println("conversión de vídeo con", e.Name)
			return
		}
	}
	log.Println("ningún codificador H.264 funciona en este equipo")
}

// ---------- Análisis de archivos ----------

type probeOut struct {
	Streams []struct {
		Index     int               `json:"index"`
		Type      string            `json:"codec_type"`
		Codec     string            `json:"codec_name"`
		Tag       string            `json:"codec_tag_string"`
		Pix       string            `json:"pix_fmt"`
		W         int               `json:"width"`
		H         int               `json:"height"`
		Level     int               `json:"level"`
		Field     string            `json:"field_order"`
		Trans     string            `json:"color_transfer"`
		Prim      string            `json:"color_primaries"`
		Space     string            `json:"color_space"`
		Rate      string            `json:"avg_frame_rate"`
		Ch        int               `json:"channels"`
		Disp      map[string]int    `json:"disposition"`
		Tags      map[string]string `json:"tags"`
		StartTime string            `json:"start_time"`
	} `json:"streams"`
	Format struct {
		Name     string `json:"format_name"`
		Duration string `json:"duration"`
		Bitrate  string `json:"bit_rate"`
	} `json:"format"`
}

func tag(m map[string]string, k string) string {
	for a, v := range m {
		if strings.EqualFold(a, k) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func probe(f *File) error {
	if ffprobeBin == "" {
		return errors.New("falta ffprobe")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, ffprobeBin, "-v", "error", "-show_streams", "-show_format", "-of", "json", f.Path)
	quiet(c)
	var errb bytes.Buffer
	c.Stderr = &errb
	out, err := c.Output()
	var p probeOut
	if json.Unmarshal(out, &p) != nil || len(p.Streams) == 0 {
		msg := strings.TrimSpace(errb.String())
		if i := strings.LastIndex(msg, ": "); i > 0 {
			msg = msg[i+2:]
		}
		if msg == "" && err != nil {
			msg = err.Error()
		}
		return fmt.Errorf("no se puede leer el vídeo (%s)", msg)
	}
	f.Video, f.Audio, f.Subs = nil, nil, nil
	f.Format = p.Format.Name
	f.Duration, _ = strconv.ParseFloat(p.Format.Duration, 64)
	f.Bitrate, _ = strconv.ParseInt(p.Format.Bitrate, 10, 64)
	for _, s := range p.Streams {
		lang := langCode(tag(s.Tags, "language"))
		title := tag(s.Tags, "title")
		switch s.Type {
		case "video":
			if f.Video != nil || s.Disp["attached_pic"] == 1 {
				continue
			}
			v := &Video{Index: s.Index, Codec: s.Codec, Tag: s.Tag, Pix: s.Pix, W: s.W, H: s.H, Level: s.Level, Trans: s.Trans, Prim: s.Prim, Matrix: s.Space}
			v.HDR = s.Trans == "smpte2084" || s.Trans == "arib-std-b67"
			v.Inter = s.Field == "tt" || s.Field == "bb" || s.Field == "tb" || s.Field == "bt"
			if a, b, ok := strings.Cut(s.Rate, "/"); ok {
				x, _ := strconv.ParseFloat(a, 64)
				y, _ := strconv.ParseFloat(b, 64)
				if y > 0 {
					v.FPS = math.Round(x/y*1000) / 1000
				}
			}
			f.Video = v
		case "audio":
			f.Audio = append(f.Audio, Audio{Index: s.Index, Codec: s.Codec, Ch: s.Ch, Lang: lang, Title: title, Default: s.Disp["default"] == 1})
		case "subtitle":
			f.Subs = append(f.Subs, Sub{Index: s.Index, Codec: s.Codec, Lang: lang, Title: title, Forced: s.Disp["forced"] == 1 || strings.Contains(strings.ToLower(title), "forz") || strings.Contains(strings.ToLower(title), "forced")})
		}
	}
	if f.Video == nil {
		return errors.New("el archivo no tiene imagen")
	}
	if f.Duration <= 0 {
		return errors.New("no se sabe cuánto dura; puede estar incompleto")
	}
	f.Subs = append(f.Subs, sideSubs(f.Path)...)
	return nil
}

var langs = map[string]string{"spa": "es", "esp": "es", "es": "es", "cas": "es", "castellano": "es", "español": "es", "espanol": "es", "spanish": "es", "es-es": "es",
	"lat": "es-419", "latino": "es-419", "es-419": "es-419", "es-mx": "es-419", "eng": "en", "en": "en", "ingles": "en", "inglés": "en", "english": "en", "en-us": "en",
	"cat": "ca", "ca": "ca", "glg": "gl", "gl": "gl", "baq": "eu", "eus": "eu", "eu": "eu", "fre": "fr", "fra": "fr", "fr": "fr", "ger": "de", "deu": "de", "de": "de",
	"ita": "it", "it": "it", "por": "pt", "pt": "pt", "pt-br": "pt", "jpn": "ja", "ja": "ja", "kor": "ko", "ko": "ko", "chi": "zh", "zho": "zh", "zh": "zh", "rus": "ru", "ru": "ru"}

func langCode(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if v, ok := langs[s]; ok {
		return v
	}
	if s == "und" {
		return ""
	}
	return s
}

// sideSubs busca subtítulos .srt / .vtt / .ass con el mismo nombre que el vídeo.
func sideSubs(path string) []Sub {
	dir := filepath.Dir(path)
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Sub
	for _, e := range ents {
		n := strings.ToLower(e.Name())
		ext := filepath.Ext(n)
		if e.IsDir() || (ext != ".srt" && ext != ".vtt" && ext != ".ass" && ext != ".ssa") || !strings.HasPrefix(n, base) {
			continue
		}
		rest := strings.TrimSuffix(strings.TrimPrefix(n, base), ext)
		if rest != "" && !strings.ContainsRune(" ._-([", rune(rest[0])) {
			continue
		}
		s := Sub{Index: -1, Path: filepath.Join(dir, e.Name()), Codec: strings.TrimPrefix(ext, "."), Lang: "es"}
		for _, w := range strings.FieldsFunc(rest, func(r rune) bool { return strings.ContainsRune(" ._()[]", r) }) {
			if l, ok := langs[w]; ok {
				s.Lang = l
			}
			if strings.HasPrefix(w, "forz") || w == "forced" {
				s.Forced = true
			}
		}
		out = append(out, s)
	}
	return out
}

func textSub(s Sub) bool {
	switch s.Codec {
	case "subrip", "srt", "ass", "ssa", "mov_text", "webvtt", "vtt", "text":
		return true
	}
	return false
}

// ---------- Fotogramas clave ----------

const segLen = 6.0

// cutPoints elige instantes de corte separados al menos segLen segundos.
func cutPoints(keys []float64, dur float64) []float64 {
	step := math.Max(segLen, dur/2000)
	out := []float64{0}
	next := step
	for _, k := range keys {
		if k >= next && k < dur-0.5 {
			out = append(out, math.Round(k*1000)/1000)
			for next <= k {
				next += step
			}
		}
	}
	return out
}

// longestGap evita trozos larguísimos en vídeos con muy pocos fotogramas clave.
func longestGap(cuts []float64, dur float64) float64 {
	m := 0.0
	for i := range cuts {
		e := dur
		if i+1 < len(cuts) {
			e = cuts[i+1]
		}
		m = math.Max(m, e-cuts[i])
	}
	return m
}

func needKeys(f *File) bool {
	return f.Node == "" && !f.KeysDone && f.Bad == "" && !f.Missing && f.Video != nil && f.Video.Codec == "h264" && okPix(f.Video)
}

func okPix(v *Video) bool { return (v.Pix == "yuv420p" || v.Pix == "yuvj420p") && !v.Inter }

func findKeys(f *File) ([]float64, error) {
	if strings.Contains(f.Format, "matroska") {
		if k, err := mkvCues(f.Path); err == nil && len(k) > 1 {
			return k, nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, ffprobeBin, "-v", "error", "-select_streams", strconv.Itoa(f.Video.Index), "-show_entries", "packet=pts_time,flags", "-of", "csv=p=0", f.Path)
	quiet(c)
	p, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = c.Start(); err != nil {
		return nil, err
	}
	var out []float64
	sc := bufio.NewScanner(p)
	for sc.Scan() {
		t, fl, ok := strings.Cut(sc.Text(), ",")
		if ok && strings.HasPrefix(fl, "K") {
			if v, e := strconv.ParseFloat(t, 64); e == nil {
				out = append(out, v)
			}
		}
	}
	err = c.Wait()
	sort.Float64s(out)
	return out, err
}

// mkvCues lee el índice de un MKV/WebM sin recorrer el archivo entero.
func mkvCues(path string) ([]float64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	fileEnd := st.Size()
	vint := func(b []byte, keep bool) (uint64, int) {
		if len(b) == 0 || b[0] == 0 {
			return 0, 0
		}
		n := 1
		for m := byte(0x80); b[0]&m == 0; m >>= 1 {
			n++
		}
		if len(b) < n {
			return 0, 0
		}
		v := uint64(b[0])
		if !keep {
			v &= uint64(0xff >> n)
		}
		ones := !keep && v == uint64(0xff>>n)
		for i := 1; i < n; i++ {
			v = v<<8 | uint64(b[i])
			ones = ones && b[i] == 0xff
		}
		if ones {
			return math.MaxUint64, n // tamaño desconocido
		}
		return v, n
	}
	head := func(off int64) (id uint64, size int64, data int64, err error) {
		b := make([]byte, 12)
		n, e := f.ReadAt(b, off)
		if n < 2 {
			if e == nil {
				e = io.ErrUnexpectedEOF
			}
			return 0, 0, 0, e
		}
		b = b[:n]
		id, a := vint(b, true)
		if a == 0 || a > 4 {
			return 0, 0, 0, errors.New("mkv: identificador raro")
		}
		sz, c := vint(b[a:], false)
		if c == 0 {
			return 0, 0, 0, errors.New("mkv: tamaño raro")
		}
		data = off + int64(a+c)
		size = fileEnd - data
		if sz != math.MaxUint64 && int64(sz) >= 0 && int64(sz) < size {
			size = int64(sz)
		}
		return id, size, data, nil
	}
	type el struct {
		id uint64
		d  []byte
	}
	kids := func(b []byte) (out []el) {
		for len(b) > 1 {
			id, a := vint(b, true)
			if a == 0 {
				return
			}
			sz, c := vint(b[a:], false)
			if c == 0 || sz > uint64(len(b)-a-c) {
				return
			}
			out = append(out, el{id, b[a+c : a+c+int(sz)]})
			b = b[a+c+int(sz):]
		}
		return
	}
	num := func(b []byte) (v uint64) {
		for _, x := range b {
			v = v<<8 | uint64(x)
		}
		return
	}
	read := func(off, size int64) ([]byte, error) {
		if size > 64<<20 {
			return nil, errors.New("mkv: índice demasiado grande")
		}
		b := make([]byte, size)
		_, err := f.ReadAt(b, off)
		return b, err
	}
	id, size, data, err := head(0)
	if err != nil || id != 0x1A45DFA3 {
		return nil, errors.New("no es un mkv")
	}
	id, size, seg, err := head(data + size)
	if err != nil || id != 0x18538067 {
		return nil, errors.New("mkv sin contenido")
	}
	segEnd := seg + size
	scale, track, cuesAt := uint64(1000000), uint64(0), int64(-1)
	var cues []byte
	for off, i := seg, 0; off < segEnd && i < 64; i++ {
		id, size, data, err := head(off)
		if err != nil {
			break
		}
		if id == 0x1F43B675 { // empieza el vídeo: el resto se busca con SeekHead
			break
		}
		if id == 0x1549A966 || id == 0x1654AE6B || id == 0x114D9B74 || id == 0x1C53BB6B {
			b, err := read(data, size)
			if err != nil {
				return nil, err
			}
			switch id {
			case 0x1549A966:
				for _, k := range kids(b) {
					if k.id == 0x2AD7B1 {
						scale = num(k.d)
					}
				}
			case 0x1654AE6B:
				for _, t := range kids(b) {
					n, typ := uint64(0), uint64(0)
					for _, k := range kids(t.d) {
						if k.id == 0xD7 {
							n = num(k.d)
						} else if k.id == 0x83 {
							typ = num(k.d)
						}
					}
					if typ == 1 && track == 0 {
						track = n
					}
				}
			case 0x114D9B74:
				for _, s := range kids(b) {
					var sid uint64
					pos := int64(-1)
					for _, k := range kids(s.d) {
						if k.id == 0x53AB {
							sid = num(k.d)
						} else if k.id == 0x53AC {
							pos = int64(num(k.d))
						}
					}
					if sid == 0x1C53BB6B && pos >= 0 {
						cuesAt = seg + pos
					}
				}
			case 0x1C53BB6B:
				cues = b
			}
		}
		off = data + size
	}
	if cues == nil && cuesAt >= 0 {
		id, size, data, err := head(cuesAt)
		if err != nil || id != 0x1C53BB6B {
			return nil, errors.New("mkv: índice no encontrado")
		}
		if cues, err = read(data, size); err != nil {
			return nil, err
		}
	}
	if cues == nil || track == 0 {
		return nil, errors.New("mkv sin índice")
	}
	var out []float64
	for _, p := range kids(cues) {
		t, mine := uint64(0), false
		for _, k := range kids(p.d) {
			if k.id == 0xB3 {
				t = num(k.d)
			} else if k.id == 0xB7 {
				for _, q := range kids(k.d) {
					if q.id == 0xF7 && num(q.d) == track {
						mine = true
					}
				}
			}
		}
		if mine {
			out = append(out, float64(t)*float64(scale)/1e9)
		}
	}
	sort.Float64s(out)
	return out, nil
}

// ---------- Subtítulos ----------

func toUTF8(b []byte) string {
	if bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}) {
		return string(b[3:])
	}
	if len(b) > 1 && (b[0] == 0xFF && b[1] == 0xFE || b[0] == 0xFE && b[1] == 0xFF) {
		u := make([]rune, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			if b[0] == 0xFF {
				u = append(u, rune(binary.LittleEndian.Uint16(b[i:])))
			} else {
				u = append(u, rune(binary.BigEndian.Uint16(b[i:])))
			}
		}
		return string(u)
	}
	if strings.ToValidUTF8(string(b), "") == string(b) {
		return string(b)
	}
	u := make([]rune, len(b)) // Windows-1252, lo normal en .srt antiguos en español
	for i, c := range b {
		u[i] = rune(c)
		if r, ok := cp1252[c]; ok {
			u[i] = r
		}
	}
	return string(u)
}

var cp1252 = map[byte]rune{0x80: '€', 0x85: '…', 0x91: '‘', 0x92: '’', 0x93: '“', 0x94: '”', 0x95: '•', 0x96: '–', 0x97: '—'}

// subVTT devuelve la ruta de los subtítulos en WebVTT, preparándolos la primera vez.
func subVTT(f *File, i int) (string, error) {
	if i < 0 || i >= len(f.Subs) || !textSub(f.Subs[i]) {
		return "", errors.New("esos subtítulos no se pueden mostrar")
	}
	s := f.Subs[i]
	stamp := f.MTime
	src := f.Path
	if s.Path != "" {
		src = s.Path
		if st, err := os.Stat(src); err == nil {
			stamp = st.ModTime().Unix()
		}
	}
	out := filepath.Join(db.dir, "subtitulos", fmt.Sprintf("%s-%d-%d.vtt", f.ID, i, stamp))
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	tmp := out + "." + newID(4) + ".vtt"
	defer os.Remove(tmp)
	args := []string{"-v", "error", "-nostdin", "-y"}
	if s.Path != "" {
		b, err := os.ReadFile(src)
		if err != nil {
			return "", err
		}
		in := tmp + "." + s.Codec
		if err = os.WriteFile(in, []byte(toUTF8(b)), 0o600); err != nil {
			return "", err
		}
		defer os.Remove(in)
		args = append(args, "-i", in, "-map", "0:0")
	} else {
		args = append(args, "-i", src, "-map", fmt.Sprintf("0:%d", s.Index))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, ffmpegBin, append(args, "-f", "webvtt", tmp)...)
	quiet(c)
	if b, err := c.CombinedOutput(); err != nil {
		return "", fmt.Errorf("no se pudieron sacar los subtítulos: %s", strings.TrimSpace(string(b)))
	}
	return out, os.Rename(tmp, out)
}

var shotSem = make(chan struct{}, 2)

// frameShot saca una imagen del propio vídeo, para lo que no tiene cartel.
func frameShot(f *File) (string, error) {
	out := filepath.Join(db.dir, "imagenes", fmt.Sprintf("f-%s-%d.jpg", f.ID, f.MTime))
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	if f.Bad != "" || f.Missing {
		return "", errors.New("sin imagen")
	}
	if f.Node != "" {
		return out, nodeShot(f, out)
	}
	if ffmpegBin == "" {
		return "", errors.New("sin imagen")
	}
	shotSem <- struct{}{}
	defer func() { <-shotSem }()
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	tmp := out + "." + newID(4) + ".jpg"
	defer os.Remove(tmp)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	at := f.Duration * 0.18
	c := exec.CommandContext(ctx, ffmpegBin, "-v", "error", "-nostdin", "-y", "-ss", fmt.Sprintf("%.2f", at), "-i", f.Path, "-map", fmt.Sprintf("0:%d", f.Video.Index),
		"-frames:v", "1", "-vf", "scale=960:-2", "-q:v", "4", tmp)
	quiet(c)
	if err := c.Run(); err != nil {
		return "", err
	}
	if st, err := os.Stat(tmp); err != nil || st.Size() == 0 {
		return "", errors.New("sin imagen")
	}
	return out, os.Rename(tmp, out)
}
