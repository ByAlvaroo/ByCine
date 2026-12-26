package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed web
var webFS embed.FS

const version = "0.4"

// Place es un punto de partida para elegir carpeta (un disco, Vídeos, Escritorio...).
type Place struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type handler func(http.ResponseWriter, *http.Request, *Ctx) (any, error)

const (
	open = iota
	user
	admin
)

func route(mux *http.ServeMux, pat string, level int, h handler) {
	mux.HandleFunc(pat, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var c *Ctx
		var err error
		if r.Method != "GET" && r.Header.Get("X-ByCine") != "1" { // otra web no puede enviar esta cabecera
			err = apiErr{403, "origin", "Petición no permitida."}
		}
		if err == nil && level > open {
			c, err = session(r)
			if err == nil && level == admin && !c.U.Admin {
				err = apiErr{403, "admin", "Solo el administrador puede hacer esto."}
			}
		}
		var v any
		if err == nil {
			v, err = h(w, r, c)
		}
		if err != nil {
			var a apiErr
			if !errors.As(err, &a) {
				a = apiErr{500, "error", err.Error()}
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(a.Status)
			json.NewEncoder(w).Encode(map[string]string{"code": a.Code, "error": a.Msg})
			return
		}
		if v != nil {
			sendJSON(w, r, v)
		}
	})
}

func sendJSON(w http.ResponseWriter, r *http.Request, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	sendGzip(w, r, b)
}

func sendGzip(w http.ResponseWriter, r *http.Request, b []byte) {
	if len(b) > 1400 && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		g := gzip.NewWriter(w)
		g.Write(b)
		g.Close()
		return
	}
	w.Write(b)
}

func routes() http.Handler {
	m := http.NewServeMux()
	route(m, "GET /api/boot", open, func(w http.ResponseWriter, r *http.Request, _ *Ctx) (any, error) {
		db.RLock()
		defer db.RUnlock()
		return map[string]any{"name": db.Config.Name, "setup": len(db.Users) == 0, "local": isThisPC(r), "version": version}, nil
	})
	route(m, "POST /api/setup", open, handleSetup)
	route(m, "POST /api/login", open, handleLogin)
	route(m, "POST /api/invite", open, handleInvite)
	route(m, "POST /api/logout", open, handleLogout)
	route(m, "GET /api/me", user, apiMe)
	route(m, "POST /api/me", user, apiMePrefs)
	route(m, "GET /api/catalog", user, apiCatalog)
	route(m, "GET /api/home", user, apiHome)
	route(m, "GET /api/people", user, apiPeople)
	route(m, "GET /api/title/{id}", user, apiTitle)
	route(m, "GET /api/person/{id}", user, apiPerson)
	route(m, "POST /api/list", user, apiList)
	route(m, "POST /api/seen", user, apiSeen)
	route(m, "POST /api/play", user, apiPlay)
	route(m, "POST /api/play/{id}/beat", user, apiBeat)
	route(m, "POST /api/play/{id}/stop", user, apiStop)
	adminRoutes(m)
	nodeRoutes(m)

	m.HandleFunc("GET /v/{id}/{name}", handleMedia)
	m.HandleFunc("GET /img/t/{size}/{name}", func(w http.ResponseWriter, r *http.Request) {
		if _, err := session(r); err != nil {
			http.Error(w, "", 403)
			return
		}
		p, err := tmdbImage(r.PathValue("size"), r.PathValue("name"))
		serveImage(w, r, p, err)
	})
	m.HandleFunc("GET /img/u/{name}", func(w http.ResponseWriter, r *http.Request) {
		n := r.PathValue("name")
		if _, err := session(r); err != nil || !strings.HasPrefix(n, "u-") || strings.ContainsAny(n, `/\`) {
			http.Error(w, "", 403)
			return
		}
		p := filepath.Join(db.dir, "imagenes", n)
		_, err := os.Stat(p)
		serveImage(w, r, p, err)
	})
	m.HandleFunc("GET /img/f/{id}", func(w http.ResponseWriter, r *http.Request) {
		c, err := session(r)
		if err != nil {
			http.Error(w, "", 403)
			return
		}
		db.RLock()
		var f *File
		if x := db.Files[r.PathValue("id")]; x != nil && canSee(&c.U, db.Titles[x.TitleID]) && fileOK(&c.U, x) {
			cp := *x
			f = &cp
		}
		db.RUnlock()
		if f == nil {
			http.NotFound(w, r)
			return
		}
		p, err := frameShot(f)
		serveImage(w, r, p, err)
	})
	m.HandleFunc("GET /manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		db.RLock()
		n := db.Config.Name
		db.RUnlock()
		w.Header().Set("Content-Type", "application/manifest+json")
		w.Header().Set("Cache-Control", "no-cache")
		json.NewEncoder(w).Encode(map[string]any{"name": n, "short_name": n, "lang": "es", "start_url": "/", "scope": "/", "id": "/", "display": "standalone",
			"background_color": "#17282a", "theme_color": "#17282a", "icons": []map[string]string{
				{"src": "/icono-192.png", "sizes": "192x192", "type": "image/png"},
				{"src": "/icono-512.png", "sizes": "512x512", "type": "image/png"},
				{"src": "/icono-512.png", "sizes": "512x512", "type": "image/png", "purpose": "maskable"}}})
	})
	m.HandleFunc("GET /", staticFiles())
	return secure(m)
}

func secure(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		x := w.Header()
		x.Set("X-Content-Type-Options", "nosniff")
		x.Set("X-Frame-Options", "DENY")
		x.Set("Referrer-Policy", "no-referrer")
		x.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; worker-src 'self' blob:; connect-src 'self' blob:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.ServeHTTP(w, r)
	})
}

func serveImage(w http.ResponseWriter, r *http.Request, p string, err error) {
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "", 404)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=2592000")
	http.ServeFile(w, r, p)
}

func staticFiles() http.HandlerFunc {
	type asset struct {
		b    []byte
		ct   string
		etag string
	}
	files := map[string]asset{}
	types := map[string]string{".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".png": "image/png", ".svg": "image/svg+xml", ".woff2": "font/woff2"}
	fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := webFS.ReadFile(p)
			h := sha1.Sum(b)
			files[strings.TrimPrefix(p, "web")] = asset{b, types[filepath.Ext(p)], fmt.Sprintf(`"%x"`, h[:8])}
		}
		return nil
	})
	return func(w http.ResponseWriter, r *http.Request) {
		a, ok := files[r.URL.Path]
		if !ok {
			if strings.Contains(filepath.Base(r.URL.Path), ".") || strings.HasPrefix(r.URL.Path, "/api/") {
				http.NotFound(w, r)
				return
			}
			a = files["/index.html"]
		}
		w.Header().Set("Content-Type", a.ct)
		w.Header().Set("ETag", a.etag)
		w.Header().Set("Cache-Control", "no-cache")
		if r.Header.Get("If-None-Match") == a.etag {
			w.WriteHeader(304)
			return
		}
		if strings.HasPrefix(a.ct, "text/") {
			sendGzip(w, r, a.b)
		} else {
			w.Write(a.b)
		}
	}
}

// ---------- Qué puede ver cada uno ----------

func fileOK(u *User, f *File) bool {
	if u.Admin || len(u.Limits.Folders) == 0 {
		return true
	}
	for _, x := range u.Limits.Folders {
		if x == f.FolderID {
			return true
		}
	}
	return false
}

func canSee(u *User, t *Title) bool {
	if t == nil {
		return false
	}
	if u.Admin || u.Limits.MaxAge == 0 {
		return true
	}
	if t.Kind == "video" { // los vídeos propios no llevan edad salvo que se la pongas
		return t.Age <= u.Limits.MaxAge
	}
	return t.Age >= 0 && t.Age <= u.Limits.MaxAge
}

// filesBy agrupa los archivos visibles por título, ordenados. Con el cerrojo cogido.
func filesBy(u *User) map[string][]*File {
	m := map[string][]*File{}
	for _, f := range db.Files {
		if f.Bad != "" && !u.Admin { // lo que no se puede leer solo lo ve el administrador
			continue
		}
		if t := db.Titles[f.TitleID]; canSee(u, t) && fileOK(u, f) {
			m[f.TitleID] = append(m[f.TitleID], f)
		}
	}
	for _, l := range m {
		sortFiles(l)
	}
	return m
}

func sortFiles(l []*File) {
	ord := func(s int) int {
		if s == 0 { // los especiales, al final
			return 9999
		}
		return s
	}
	sort.Slice(l, func(i, j int) bool {
		a, b := l[i], l[j]
		if a.Season != b.Season {
			return ord(a.Season) < ord(b.Season)
		}
		if a.Episode != b.Episode {
			return a.Episode < b.Episode
		}
		if a.Bad != b.Bad {
			return a.Bad == ""
		}
		if a.Missing != b.Missing { // la copia que se puede ver ahora, primero
			return !a.Missing
		}
		if a.Video != nil && b.Video != nil && a.Video.H != b.Video.H {
			return a.Video.H > b.Video.H
		}
		return a.Path < b.Path
	})
}

type Card struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`
	Original string   `json:"original,omitempty"`
	Year     int      `json:"year,omitempty"`
	Genres   []string `json:"genres,omitempty"`
	Poster   string   `json:"poster,omitempty"`
	Shot     string   `json:"shot,omitempty"`
	Backdrop string   `json:"backdrop,omitempty"`
	Rating   float64  `json:"rating,omitempty"`
	Age      int      `json:"age"`
	Minutes  int      `json:"minutes,omitempty"`
	Eps      int      `json:"eps,omitempty"`
	Seasons  int      `json:"seasons,omitempty"`
	Res      int      `json:"res,omitempty"`
	Added    int64    `json:"added"`
	Seen     float64  `json:"seen,omitempty"` // 1 = vista
	Listed   bool     `json:"listed,omitempty"`
	Status   string   `json:"status,omitempty"`
}

func makeCard(u *User, t *Title, fl []*File) Card {
	c := Card{ID: t.ID, Kind: t.Kind, Name: t.Name, Original: t.Original, Year: t.Year, Genres: t.Genres, Poster: t.Poster, Backdrop: t.Backdrop, Rating: t.Rating, Age: t.Age}
	if len(fl) > 0 {
		c.Shot = fl[0].ID
		c.Minutes = int(fl[0].Duration/60 + 0.5)
	}
	prog := db.Progress[u.ID]
	ss, eps, seen, done := map[int]bool{}, map[string]bool{}, map[string]bool{}, 0
	for _, f := range fl {
		c.Added = max(c.Added, f.Added.Unix())
		if f.Video != nil {
			c.Res = max(c.Res, resOf(f.Video))
		}
		ep := fmt.Sprint(f.Season, "x", f.Episode)
		if p := prog[f.ID]; p != nil && p.Done {
			done++
			seen[ep] = true
		}
		ss[f.Season], eps[ep] = true, true
	}
	if t.Kind == "video" {
		c.Added = t.Added.Unix()
	}
	if t.Kind == "show" {
		c.Eps, c.Seasons = len(eps), len(ss)
		if len(fl) > 0 {
			c.Seen = float64(len(seen)) / float64(len(eps))
		}
	} else if done > 0 {
		c.Seen = 1
	}
	for _, x := range db.List[u.ID] {
		if x == t.ID {
			c.Listed = true
		}
	}
	if u.Admin && t.Kind != "video" {
		c.Status = t.Status
	}
	return c
}

func apiMe(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	db.RLock()
	defer db.RUnlock()
	pend, rev := 0, 0
	if c.U.Admin {
		for _, d := range db.Devices {
			if !d.Approved && !d.Blocked {
				pend++
			}
		}
		for _, t := range db.Titles {
			if t.Status == "review" || t.Status == "none" && t.Tried {
				rev++
			}
		}
	}
	return map[string]any{"id": c.U.ID, "name": c.U.Name, "admin": c.U.Admin, "owner": c.U.Owner, "audioPref": c.U.AudioPref, "subPref": c.U.SubPref, "device": c.D.Num, "deviceModel": c.D.Model,
		"app": db.Config.Name, "version": version, "pending": pend, "review": rev, "libVer": strconv.FormatInt(db.libVer, 36)}, nil
}

func apiMePrefs(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	var in struct {
		Audio *string `json:"audioPref"`
		Sub   *string `json:"subPref"`
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	db.Lock()
	defer db.Unlock()
	if u := db.Users[c.U.ID]; u != nil {
		if in.Audio != nil {
			u.AudioPref = clip(*in.Audio, 10)
		}
		if in.Sub != nil {
			u.SubPref = clip(*in.Sub, 10)
		}
		db.touchMain()
	}
	return map[string]any{"ok": true}, nil
}

func apiCatalog(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	db.RLock()
	defer db.RUnlock()
	out := []Card{}
	for id, fl := range filesBy(&c.U) {
		out = append(out, makeCard(&c.U, db.Titles[id], fl))
	}
	sort.Slice(out, func(i, j int) bool { return norm(out[i].Name) < norm(out[j].Name) })
	return map[string]any{"titles": out, "ver": strconv.FormatInt(db.libVer, 36)}, nil
}

type Resume struct {
	Title Card    `json:"title"`
	File  string  `json:"file"`
	Label string  `json:"label"`
	Pos   float64 `json:"pos"`
	Dur   float64 `json:"dur"`
	Still string  `json:"still,omitempty"`
	at    time.Time
}

// nextUp dice qué toca ver de un título: lo que está a medias o el capítulo siguiente.
func nextUp(prog map[string]*Progress, fl []*File) (f *File, pos float64, at time.Time) {
	var last *File
	for _, x := range fl {
		if p := prog[x.ID]; p != nil && p.At.After(at) {
			last, at = x, p.At
		}
	}
	if last == nil {
		return nil, 0, at
	}
	if p := prog[last.ID]; !p.Done {
		return last, p.Pos, at
	}
	past := false
	for _, x := range fl {
		if x == last {
			past = true
			continue
		}
		if past && (x.Season != last.Season || x.Episode != last.Episode) {
			if p := prog[x.ID]; p == nil || !p.Done {
				pos := 0.0
				if p != nil {
					pos = p.Pos
				}
				return x, pos, at
			}
		}
	}
	return nil, 0, at
}

func epLabel(t *Title, f *File) string {
	if t.Kind != "show" {
		return ""
	}
	s := fmt.Sprintf("T%d E%d", f.Season, f.Episode)
	if f.Season == 0 {
		s = fmt.Sprintf("Especial %d", f.Episode)
	}
	if f.EpName != "" {
		s += " " + f.EpName
	}
	return s
}

func apiHome(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	db.RLock()
	defer db.RUnlock()
	by := filesBy(&c.U)
	res := []Resume{}
	for id, fl := range by {
		t := db.Titles[id]
		f, pos, at := nextUp(db.Progress[c.U.ID], fl)
		if f == nil || time.Since(at) > 120*24*time.Hour || t.Kind != "show" && pos == 0 {
			continue
		}
		res = append(res, Resume{makeCard(&c.U, t, fl), f.ID, epLabel(t, f), pos, f.Duration, f.Still, at})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].at.After(res[j].at) })
	if len(res) > 20 {
		res = res[:20]
	}
	list := []string{}
	for _, x := range db.List[c.U.ID] {
		if by[x] != nil {
			list = append(list, x)
		}
	}
	return map[string]any{"resume": res, "list": list}, nil
}

type PersonCard struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Photo string `json:"photo,omitempty"`
	N     int    `json:"n"`
	Job   string `json:"job,omitempty"`
}

func apiPeople(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	db.RLock()
	defer db.RUnlock()
	m := map[string]*PersonCard{}
	for id := range filesBy(&c.U) {
		t := db.Titles[id]
		seen := map[string]bool{}
		for i, l := range [][]Credit{t.Cast, t.Crew} {
			for _, p := range l {
				k := norm(p.Name) // la misma persona puede tener dos números si vienen de bases distintas
				if seen[k] {
					continue
				}
				seen[k] = true
				x := m[k]
				if x == nil {
					x = &PersonCard{ID: p.ID, Name: p.Name, Photo: p.Photo}
					if i == 1 {
						x.Job = p.Role
					}
					m[k] = x
				}
				if i == 0 {
					x.Job = ""
				}
				if x.Photo == "" {
					x.Photo = p.Photo
				}
				x.N++
			}
		}
	}
	out := make([]PersonCard, 0, len(m))
	for _, p := range m {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].N != out[j].N {
			return out[i].N > out[j].N
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

type Ep struct {
	File    string  `json:"file"`
	Season  int     `json:"season"`
	Episode int     `json:"episode"`
	EpEnd   int     `json:"epEnd,omitempty"`
	Name    string  `json:"name,omitempty"`
	Text    string  `json:"text,omitempty"`
	Still   string  `json:"still,omitempty"`
	Dur     float64 `json:"dur"`
	Pos     float64 `json:"pos"`
	Done    bool    `json:"done"`
	Res     int     `json:"res"`
	HDR     bool    `json:"hdr,omitempty"`
	Size    int64   `json:"size"`
	Audio   []Audio `json:"audio"`
	Subs    []Track `json:"subs"`
	Bad     string  `json:"bad,omitempty"`
	Missing bool    `json:"missing,omitempty"`
	Path    string  `json:"path,omitempty"`
	How     string  `json:"how,omitempty"`
	Why     string  `json:"why,omitempty"`   // por qué no está disponible ahora
	Where   string  `json:"where,omitempty"` // carpeta en la que está
}

type Track struct {
	I      int    `json:"i"`
	Lang   string `json:"lang"`
	Title  string `json:"title,omitempty"`
	Forced bool   `json:"forced,omitempty"`
}

func subTracks(f *File) []Track {
	out := []Track{}
	for i, s := range f.Subs {
		if textSub(s) {
			out = append(out, Track{i, s.Lang, s.Title, s.Forced})
		}
	}
	return out
}

func apiTitle(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	db.RLock()
	defer db.RUnlock()
	t := db.Titles[r.PathValue("id")]
	if !canSee(&c.U, t) {
		return nil, apiErr{404, "none", "Ese título no está en la videoteca."}
	}
	by := filesBy(&c.U)
	fl := by[t.ID]
	if len(fl) == 0 {
		return nil, apiErr{404, "none", "Ese título no está en la videoteca."}
	}
	prog := db.Progress[c.U.ID]
	where := map[string]string{}
	for _, f := range db.Config.Folders {
		where[f.ID] = f.Name
	}
	eps := []Ep{}
	for _, f := range fl {
		e := Ep{File: f.ID, Season: f.Season, Episode: f.Episode, EpEnd: f.EpEnd, Name: f.EpName, Text: f.EpText, Still: f.Still, Dur: f.Duration, Size: f.Size, Audio: f.Audio, Subs: subTracks(f), Bad: f.Bad, Missing: f.Missing}
		if f.Video != nil {
			e.Res, e.HDR = resOf(f.Video), f.Video.HDR
		}
		if p := prog[f.ID]; p != nil {
			e.Pos, e.Done = p.Pos, p.Done
		}
		e.Where = where[f.FolderID]
		if f.Missing {
			e.Why = db.whyMissing(f)
		}
		if c.U.Admin {
			e.Path = f.shown()
			switch {
			case f.Node != "":
				if n := db.node(f.Node); n != nil {
					e.How = "Está en el ordenador «" + n.Name + "»"
				}
			case f.Bad != "" || f.Video == nil:
			case canDirect(f, nil):
				e.How = "Se emite tal cual"
			case canCopy(f):
				e.How = "Se emite sin perder calidad"
			case f.Video.Codec == "h264" && okPix(f.Video) && !f.KeysDone:
				e.How = "Preparándose"
			default:
				e.How = "Se convierte al reproducir (" + strings.ToUpper(f.Video.Codec) + ")"
			}
		}
		eps = append(eps, e)
	}
	out := map[string]any{"card": makeCard(&c.U, t, fl), "overview": t.Overview, "tagline": t.Tagline, "country": t.Country, "cast": t.Cast, "crew": t.Crew, "files": eps, "seasons": t.Seasons, "runtime": t.Runtime}
	if f, pos, _ := nextUp(prog, fl); f != nil {
		out["next"] = map[string]any{"file": f.ID, "pos": pos, "label": epLabel(t, f)}
	}
	if c.U.Admin {
		out["tmdb"], out["locked"], out["guess"] = t.TMDB, t.Locked, t.GuessN
	}
	// Parecidas: comparten reparto, dirección o géneros.
	mine := map[string]float64{}
	for i, p := range t.Cast {
		if i < 15 {
			mine["p"+p.ID] = 2.5
		}
	}
	for _, p := range t.Crew {
		mine["p"+p.ID] = 2
	}
	for _, g := range t.Genres {
		mine["g"+g] = 1
	}
	type sc struct {
		id string
		v  float64
	}
	var like []sc
	for id := range by {
		o := db.Titles[id]
		if o == t || (o.Kind == "video") != (t.Kind == "video") {
			continue
		}
		v := 0.0
		for i, p := range o.Cast {
			if i < 15 {
				v += mine["p"+p.ID]
			}
		}
		for _, p := range o.Crew {
			v += mine["p"+p.ID]
		}
		for _, g := range o.Genres {
			v += mine["g"+g]
		}
		if v >= 1 {
			like = append(like, sc{id, v + o.Rating/20})
		}
	}
	sort.Slice(like, func(i, j int) bool { return like[i].v > like[j].v })
	ids := []string{}
	for i, x := range like {
		if i < 12 {
			ids = append(ids, x.id)
		}
	}
	out["like"] = ids
	return out, nil
}

func apiPerson(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	id := r.PathValue("id")
	db.RLock()
	key := db.Config.TMDBKey
	p := db.People[id]
	type role struct {
		ID   string `json:"id"`
		Role string `json:"role"`
	}
	here := []role{}
	have := map[string]string{}
	name, photo, wq := "", "", ""
	by := filesBy(&c.U)
	for tid := range by {
		for _, l := range [][]Credit{db.Titles[tid].Cast, db.Titles[tid].Crew} {
			for _, x := range l {
				if x.ID == id {
					name = x.Name
					if x.Q != "" {
						wq = x.Q
					}
				}
			}
		}
	}
	key1 := norm(name)
	for tid := range by {
		t := db.Titles[tid]
		if t.TMDB > 0 {
			have[t.Kind+strconv.Itoa(t.TMDB)] = tid
		}
		if t.Hint > 0 {
			have[t.Kind+strconv.Itoa(t.Hint)] = tid
		}
		if strings.HasPrefix(t.Wiki, "Q") {
			have[t.Kind+"-"+t.Wiki[1:]] = tid
		}
		hit := false
		var rs []string
		for _, l := range [][]Credit{t.Cast, t.Crew} {
			for _, x := range l {
				// También por el nombre: puede venir de otra base de datos con otro número.
				if name != "" && (x.ID == id || norm(x.Name) == key1) {
					hit = true
					if x.Photo != "" {
						photo = x.Photo
					}
					if x.Role != "" {
						rs = append(rs, x.Role)
					}
				}
			}
		}
		if hit {
			here = append(here, role{tid, strings.Join(rs, " / ")})
		}
	}
	db.RUnlock()
	if name == "" {
		return nil, apiErr{404, "none", "Esa persona no sale en nada de la videoteca."}
	}
	own := strings.HasPrefix(id, "n") // de las bases abiertas, que no piden clave
	if (p == nil || time.Since(p.Fetched) > 60*24*time.Hour) && (key != "" || own) {
		n, err := (*Person)(nil), error(nil)
		if own {
			n, err = openPerson(id, name, wq)
		} else {
			n, err = fetchPerson(key, id)
		}
		if err == nil {
			p = n
			db.Lock()
			db.People[id] = n
			db.dirty[1] = true
			db.Unlock()
		}
	}
	out := map[string]any{"id": id, "name": name, "photo": photo, "here": here}
	if p != nil {
		rest := []Film{}
		for _, f := range p.Films {
			if have[f.Kind+strconv.Itoa(f.TMDB)] == "" {
				rest = append(rest, f)
			}
		}
		out["bio"], out["birthday"], out["deathday"], out["place"], out["films"] = p.Bio, p.Birthday, p.Deathday, p.Place, rest
		if p.Photo != "" {
			out["photo"] = p.Photo
		}
	}
	return out, nil
}

func inCredits(t *Title, id string) bool {
	for _, l := range [][]Credit{t.Cast, t.Crew} {
		for _, x := range l {
			if x.ID == id {
				return true
			}
		}
	}
	return false
}

func apiList(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	var in struct {
		ID string `json:"id"`
		On bool   `json:"on"`
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	db.Lock()
	defer db.Unlock()
	if !canSee(&c.U, db.Titles[in.ID]) {
		return nil, apiErr{404, "none", "Ese título no está en la videoteca."}
	}
	l := []string{}
	if in.On {
		l = append(l, in.ID)
	}
	for _, x := range db.List[c.U.ID] {
		if x != in.ID {
			l = append(l, x)
		}
	}
	db.List[c.U.ID] = l
	db.touchUse()
	return map[string]any{"ok": true}, nil
}

func progressOf(uid string) map[string]*Progress {
	m := db.Progress[uid]
	if m == nil {
		m = map[string]*Progress{}
		db.Progress[uid] = m
	}
	return m
}

func apiSeen(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	var in struct {
		File   string `json:"file"`
		Title  string `json:"title"`
		Season *int   `json:"season"`
		On     bool   `json:"on"`
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	db.Lock()
	defer db.Unlock()
	m := progressOf(c.U.ID)
	for _, f := range db.Files {
		if f.ID == in.File || in.Title != "" && f.TitleID == in.Title && (in.Season == nil || *in.Season == f.Season) {
			if in.On {
				m[f.ID] = &Progress{0, f.Duration, true, time.Now()}
			} else {
				delete(m, f.ID)
			}
		}
	}
	db.touchUse()
	return map[string]any{"ok": true}, nil
}

func apiPlay(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	in := struct {
		File    string          `json:"file"`
		Audio   int             `json:"audio"`
		Quality int             `json:"quality"`
		Caps    map[string]bool `json:"caps"`
	}{Audio: -1, Quality: -1}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	db.RLock()
	f := db.Files[in.File]
	if f == nil || !fileOK(&c.U, f) || !canSee(&c.U, db.Titles[f.TitleID]) {
		db.RUnlock()
		return nil, apiErr{404, "none", "Ese vídeo no está en la videoteca."}
	}
	file, t := *f, *db.Titles[f.TitleID]
	pos := 0.0
	if p := db.Progress[c.U.ID][f.ID]; p != nil && !p.Done {
		pos = p.Pos
	}
	var next map[string]any
	if t.Kind == "show" {
		past := false
		for _, x := range filesBy(&c.U)[t.ID] {
			if x.ID == f.ID {
				past = true
			} else if past && (x.Season != f.Season || x.Episode != f.Episode) && x.Bad == "" {
				next = map[string]any{"file": x.ID, "label": epLabel(&t, x), "still": x.Still}
				break
			}
		}
	}
	db.RUnlock()

	p, qs, err := startPlay(c, file, t, in.Audio, in.Quality, in.Caps)
	if err != nil {
		return nil, err
	}
	db.Lock()
	label := t.Name
	if p.Sub != "" {
		label += " " + p.Sub
	}
	if n := len(db.Events); n == 0 || db.Events[n-1].What != "ve "+label || db.Events[n-1].User != c.U.Name {
		db.event(c.U.Name, devName(&c.D), "ve "+label, c.IP)
	}
	db.Unlock()
	src := "/v/" + p.ID + "/lista.m3u8"
	if p.Mode == "direct" {
		src = "/v/" + p.ID + "/video"
	}
	return map[string]any{"id": p.ID, "mode": p.Mode, "src": src, "dur": file.Duration, "pos": pos, "title": t.Name, "titleId": t.ID, "kind": t.Kind, "label": epLabel(&t, f), "year": t.Year,
		"poster": t.Poster, "backdrop": t.Backdrop, "audio": file.Audio, "audioIdx": p.AudioIdx, "subs": subTracks(&file), "qualities": qs, "quality": p.Quality, "next": next, "remote": c.Remote, "subPref": c.U.SubPref}, nil
}

func apiBeat(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	var in struct {
		Pos    float64 `json:"pos"`
		Paused bool    `json:"paused"`
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	p := getPlay(r.PathValue("id"))
	if p == nil || p.UserID != c.U.ID {
		return nil, apiErr{410, "gone", "Esta reproducción ya no está activa."}
	}
	others := 0
	plays.Lock()
	for _, x := range plays.m {
		if x != p && x.UserID == p.UserID {
			x.Lock()
			if x.live() {
				others++
			}
			x.Unlock()
		}
	}
	plays.Unlock()
	p.Lock()
	if p.Killed != "" {
		m := p.Killed
		p.Unlock()
		return nil, apiErr{403, "killed", m}
	}
	if m := c.U.Limits.MaxScreens; !p.live() && m > 0 && others >= m && !c.U.Admin {
		p.Unlock()
		return nil, apiErr{403, "screens", "Esta cuenta se está usando en otra pantalla."}
	}
	p.Beat, p.Used, p.Pos, p.Paused = time.Now(), time.Now(), in.Pos, in.Paused
	fid, dur := p.File.ID, p.File.Duration
	n, rid := p.node, p.rid
	tell := n != nil && time.Since(p.told) > time.Minute
	if tell {
		p.told = time.Now()
	}
	p.Unlock()
	if tell { // que el otro ordenador sepa que se sigue viendo y no se suspenda
		go nodeCall(n, "POST", "/api/nodo/ver/"+rid+"/sigue", map[string]any{"pos": in.Pos, "paused": in.Paused}, nil, 10*time.Second)
	}
	if in.Pos > 5 && in.Pos <= dur+5 {
		db.Lock()
		m := progressOf(c.U.ID)
		done := in.Pos > dur*0.93 || dur-in.Pos < 60 && dur > 600
		if done {
			in.Pos = 0
		}
		m[fid] = &Progress{in.Pos, dur, done, time.Now()}
		db.touchUse()
		db.Unlock()
	}
	return map[string]any{"ok": true}, nil
}

func apiStop(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	id := r.PathValue("id")
	stopPlays(func(p *Play) bool { return p.ID == id && p.UserID == c.U.ID })
	return map[string]any{"ok": true}, nil
}

func devName(d *Device) string {
	if d.Name != "" {
		return d.Name
	}
	if d.Model != "" {
		return d.Model
	}
	return "Dispositivo"
}

// ---------- Administrador ----------

func adminRoutes(m *http.ServeMux) {
	route(m, "GET /api/admin/state", admin, adminState)
	route(m, "GET /api/admin/browse", admin, adminBrowse)
	route(m, "POST /api/admin/folders", admin, adminFolder)
	route(m, "DELETE /api/admin/folders/{id}", admin, adminFolderDel)
	route(m, "POST /api/admin/invite", admin, adminInvite)
	route(m, "POST /api/admin/nodes", admin, adminNode)
	route(m, "DELETE /api/admin/nodes/{id}", admin, adminNodeDel)
	route(m, "POST /api/admin/share", admin, adminShare)
	route(m, "POST /api/admin/scan", admin, func(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
		db.Lock()
		if r.URL.Query().Get("all") == "1" {
			for _, t := range db.Titles {
				if t.TMDB == 0 {
					t.Tried = false
				}
			}
		}
		db.Unlock()
		startScan()
		return map[string]any{"ok": true}, nil
	})
	route(m, "POST /api/admin/users", admin, adminUser)
	route(m, "DELETE /api/admin/users/{id}", admin, adminUserDel)
	route(m, "POST /api/admin/devices/{id}", admin, adminDevice)
	route(m, "DELETE /api/admin/devices/{id}", admin, adminDeviceDel)
	route(m, "POST /api/admin/plays/{id}/stop", admin, func(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
		if p := getPlay(r.PathValue("id")); p != nil {
			p.Lock()
			p.Killed = "El administrador ha detenido esta reproducción."
			if p.proc != nil {
				p.proc.cancel()
			}
			p.Unlock()
		}
		return map[string]any{"ok": true}, nil
	})
	route(m, "POST /api/admin/settings", admin, adminSettings)
	route(m, "GET /api/admin/search", admin, adminSearch)
	route(m, "POST /api/admin/title/{id}", admin, adminTitle)
	route(m, "POST /api/admin/title/{id}/match", admin, adminMatch)
	route(m, "POST /api/admin/title/{id}/poster", admin, adminPoster)
	route(m, "GET /api/admin/remote", admin, func(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) { return tailState(), nil })
	route(m, "POST /api/admin/remote", admin, func(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
		var in struct {
			On bool `json:"on"`
		}
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return tailSet(in.On)
	})
}

func adminState(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	type devOut struct {
		Device
		Watching string `json:"watching,omitempty"`
		Active   bool   `json:"active"`
	}
	type userOut struct {
		ID      string    `json:"id"`
		Name    string    `json:"name"`
		Admin   bool      `json:"admin"`
		Owner   bool      `json:"owner"`
		Paused  bool      `json:"paused"`
		Expired bool      `json:"expired"`
		Limits  Limits    `json:"limits"`
		Created time.Time `json:"created"`
		Last    time.Time `json:"last"`
		Devices []devOut  `json:"devices"`
		Seen    int       `json:"seen"`
	}
	type nowOut struct {
		ID      string  `json:"id"`
		User    string  `json:"user"`
		Device  string  `json:"device"`
		Num     int     `json:"num"`
		Title   string  `json:"title"`
		Sub     string  `json:"sub"`
		Pos     float64 `json:"pos"`
		Dur     float64 `json:"dur"`
		Paused  bool    `json:"paused"`
		Mode    string  `json:"mode"`
		Quality int     `json:"quality"`
		Remote  bool    `json:"remote"`
	}
	db.RLock()
	defer db.RUnlock()
	now := []nowOut{}
	watch := map[string]string{}
	plays.Lock()
	for _, p := range plays.m {
		p.Lock()
		if p.live() {
			n := nowOut{ID: p.ID, User: p.User, Title: p.Title, Sub: p.Sub, Pos: p.Pos, Dur: p.File.Duration, Paused: p.Paused, Mode: p.Mode, Quality: p.Quality, Remote: p.Remote}
			if d := db.Devices[p.DeviceID]; d != nil {
				n.Device, n.Num = devName(d), d.Num
			}
			now = append(now, n)
			watch[p.DeviceID] = strings.TrimSpace(p.Title + " " + p.Sub)
		}
		p.Unlock()
	}
	plays.Unlock()
	sort.Slice(now, func(i, j int) bool { return now[i].ID < now[j].ID })

	sess := map[string]bool{}
	for _, s := range db.Sessions {
		sess[s.DeviceID] = true
	}
	users := []userOut{}
	for _, u := range db.Users {
		o := userOut{ID: u.ID, Name: u.Name, Admin: u.Admin, Owner: u.Owner, Paused: u.Paused, Expired: expired(u), Limits: u.Limits, Created: u.Created, Devices: []devOut{}}
		for _, d := range db.Devices {
			if d.UserID == u.ID {
				o.Devices = append(o.Devices, devOut{*d, watch[d.ID], sess[d.ID]})
				if d.Last.After(o.Last) {
					o.Last = d.Last
				}
			}
		}
		sort.Slice(o.Devices, func(i, j int) bool { return o.Devices[i].Num < o.Devices[j].Num })
		for _, p := range db.Progress[u.ID] {
			if p.Done {
				o.Seen++
			}
		}
		users = append(users, o)
	}
	sort.Slice(users, func(i, j int) bool {
		if users[i].Owner != users[j].Owner {
			return users[i].Owner
		}
		if users[i].Admin != users[j].Admin {
			return users[i].Admin
		}
		return norm(users[i].Name) < norm(users[j].Name)
	})
	type foldOut struct {
		Folder
		Files   int   `json:"files"`
		Size    int64 `json:"size"`
		Offline bool  `json:"offline"`
	}
	st := scanStatus()
	folders := []foldOut{}
	for _, f := range db.Config.Folders {
		o := foldOut{Folder: *f}
		for _, x := range db.Files {
			if x.FolderID == f.ID {
				o.Files++
				o.Size += x.Size
			}
		}
		for _, x := range st.Offline {
			o.Offline = o.Offline || x == f.ID
		}
		folders = append(folders, o)
	}
	type badOut struct {
		Path string `json:"path"`
		Why  string `json:"why"`
	}
	bads := []badOut{}
	for _, f := range db.Files {
		if f.Bad != "" {
			bads = append(bads, badOut{f.shown(), f.Bad})
		}
	}
	sort.Slice(bads, func(i, j int) bool { return bads[i].Path < bads[j].Path })
	review := []Card{}
	by := filesBy(&c.U)
	for id, t := range db.Titles {
		if t.Status == "review" || t.Status == "none" {
			review = append(review, makeCard(&c.U, t, by[id]))
		}
	}
	sort.Slice(review, func(i, j int) bool { return norm(review[i].Name) < norm(review[j].Name) })
	ev := append([]Event{}, db.Events[max(0, len(db.Events)-200):]...)
	for i, j := 0, len(ev)-1; i < j; i, j = i+1, j-1 {
		ev[i], ev[j] = ev[j], ev[i]
	}
	key := ""
	if k := db.Config.TMDBKey; k != "" {
		key = "termina en " + k[max(0, len(k)-4):]
	}
	return map[string]any{"now": now, "users": users, "folders": folders, "scan": st, "bad": bads, "review": review, "events": ev,
		"settings": map[string]any{"name": db.Config.Name, "tmdb": key, "remoteQuality": db.Config.RemoteQuality, "autostart": autostart(), "encoder": encoder.Label, "ffmpeg": ffmpegBin != "", "data": db.dir},
		"urls":     localURLs(), "nodes": nodesOut(), "share": map[string]any{"on": db.Config.ShareCode != "", "code": db.Config.ShareCode, "host": hostName()}}, nil
}

func adminBrowse(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	p := r.URL.Query().Get("path")
	type ent struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	if p == "" {
		return map[string]any{"path": "", "dirs": roots()}, nil
	}
	p = filepath.Clean(p)
	es, err := os.ReadDir(p)
	if err != nil {
		return nil, bad("dir", "No se puede abrir esa carpeta.")
	}
	dirs := []ent{}
	vids := 0
	for _, e := range es {
		if e.IsDir() && !skipDir(e.Name()) {
			dirs = append(dirs, ent{e.Name(), filepath.Join(p, e.Name())})
		} else if videoExt[strings.ToLower(filepath.Ext(e.Name()))] {
			vids++
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return norm(dirs[i].Name) < norm(dirs[j].Name) })
	up := filepath.Dir(p)
	if up == p {
		up = ""
	}
	return map[string]any{"path": p, "up": up, "dirs": dirs, "videos": vids}, nil
}

func adminFolder(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	var in struct {
		Folder
		Paths []string `json:"paths"`
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	if in.Kind != "movies" && in.Kind != "shows" && in.Kind != "other" {
		in.Kind = "auto"
	}
	type fail struct {
		Path  string `json:"path"`
		Error string `json:"error"`
	}
	fails := []fail{}
	added := 0
	if in.ID != "" {
		db.Lock()
		for _, f := range db.Config.Folders {
			if f.ID != in.ID || f.Node != "" {
				continue
			}
			if n := clip(in.Name, 40); n != "" {
				f.Name = n
			}
			if f.Kind != in.Kind { // se vuelve a colocar todo con el tipo nuevo
				f.Kind = in.Kind
				for id, x := range db.Files {
					if x.FolderID == f.ID {
						delete(db.Files, id)
					}
				}
			}
		}
		db.touchMain()
		db.touchLib()
		db.Unlock()
	} else {
		if in.Path != "" {
			in.Paths = append(in.Paths, in.Path)
		}
		for _, p := range in.Paths {
			p = strings.Trim(strings.TrimSpace(p), `"`)
			if p == "" {
				continue
			}
			if err := addFolder(filepath.Clean(p), in.Name, in.Kind); err != nil {
				fails = append(fails, fail{p, err.Error()})
			} else {
				added++
			}
		}
		if added == 0 {
			if len(fails) == 1 {
				return nil, bad("dir", fails[0].Error)
			}
			if len(fails) == 0 {
				return nil, bad("dir", "Elige al menos una carpeta.")
			}
		}
	}
	if added > 0 || in.ID != "" {
		startScan()
	}
	return map[string]any{"ok": true, "added": added, "fails": fails}, nil
}

// addFolder comprueba la carpeta y la añade. Puede tardar si está en red, así que mira el disco sin el cerrojo.
func addFolder(p, name, kind string) error {
	red := strings.HasPrefix(p, `\\`)
	if !filepath.IsAbs(p) {
		return errors.New("Escribe la ruta entera, por ejemplo D:\\Pelis.")
	}
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		if red {
			return errors.New("No se puede abrir esa carpeta de red. Comprueba que el otro ordenador está encendido y que puedes abrirla desde el Explorador de Windows.")
		}
		return errors.New("Esa carpeta no existe en este ordenador.")
	}
	vol := volumeID(p)
	sep := string(filepath.Separator)
	low := func(s string) string { return strings.TrimSuffix(strings.ToLower(s), sep) + sep }
	db.Lock()
	defer db.Unlock()
	for _, f := range db.Config.Folders {
		if f.Node != "" {
			continue
		}
		a, b := low(f.Path), low(p)
		switch {
		case a == b:
			return errors.New("Esa carpeta ya está añadida.")
		case strings.HasPrefix(b, a):
			return errors.New("Ya se está leyendo, porque está dentro de «" + f.Path + "».")
		case strings.HasPrefix(a, b):
			return errors.New("Contiene otra carpeta ya añadida, «" + f.Path + "». Quita antes esa.")
		}
	}
	if name = clip(name, 40); name == "" {
		name = strings.Trim(filepath.Base(p), `\/`)
		if name == "" || name == "." { // un disco entero
			name = "Disco " + strings.TrimSuffix(p, sep)
		}
	}
	db.Config.Folders = append(db.Config.Folders, &Folder{ID: newID(4), Path: p, Name: name, Kind: kind, Vol: vol})
	db.touchMain()
	db.touchLib()
	return nil
}

func adminFolderDel(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	id := r.PathValue("id")
	db.Lock()
	dropFolders(func(f *Folder) bool { return f.ID == id && f.Node == "" })
	db.Unlock()
	pruneTitles()
	return map[string]any{"ok": true}, nil
}

// dropFolders quita carpetas y sus archivos de la videoteca. Con el cerrojo de escritura cogido.
func dropFolders(match func(*Folder) bool) {
	gone := map[string]bool{}
	var l []*Folder
	for _, f := range db.Config.Folders {
		if match(f) {
			gone[f.ID] = true
		} else {
			l = append(l, f)
		}
	}
	if len(gone) == 0 {
		return
	}
	db.Config.Folders = l
	for k, f := range db.Files {
		if gone[f.FolderID] {
			delete(db.Files, k)
		}
	}
	// Si a alguien solo le quedaba esta carpeta, no debe pasar a verlo todo.
	for _, u := range db.Users {
		if len(u.Limits.Folders) == 0 {
			continue
		}
		keep := []string{}
		for _, x := range u.Limits.Folders {
			if !gone[x] {
				keep = append(keep, x)
			}
		}
		if len(keep) == 0 {
			keep = []string{"ninguna"}
		}
		u.Limits.Folders = keep
	}
	db.touchMain()
	db.touchLib()
}

func adminUser(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	var in struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Pass   string `json:"pass"`
		Paused bool   `json:"paused"`
		Admin  *bool  `json:"admin"` // solo lo cambia el administrador principal
		Limits Limits `json:"limits"`
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	in.Name = clip(in.Name, 30)
	if in.Name == "" {
		return nil, bad("name", "Escribe un nombre de usuario.")
	}
	l := &in.Limits
	l.MaxDevices, l.MaxScreens = min(max(l.MaxDevices, 0), 99), min(max(l.MaxScreens, 0), 99)
	if l.Until != "" {
		if _, err := time.Parse("2006-01-02", l.Until); err != nil {
			return nil, bad("until", "La fecha de caducidad no es válida.")
		}
	}
	db.RLock()
	var old User
	if u := db.Users[in.ID]; u != nil {
		old = *u
	}
	db.RUnlock()
	toAdmin := old.Admin
	if in.Admin != nil && *in.Admin != old.Admin {
		if !c.U.Owner {
			return nil, apiErr{403, "owner", "Solo el administrador principal puede nombrar o quitar administradores."}
		}
		if old.Owner {
			return nil, bad("owner", "El administrador principal no puede dejar de serlo.")
		}
		toAdmin = *in.Admin
	}
	if old.Admin && old.ID != c.U.ID && !c.U.Owner {
		return nil, apiErr{403, "owner", "Solo el administrador principal puede cambiar la cuenta de otro administrador."}
	}
	// Sin contraseña, la pone la propia persona con un enlace. Al nombrar administrador también, porque la
	// que tenía puede ser más corta de lo que se pide a quien lo controla todo.
	byLink := in.Pass == "" && (in.ID == "" || toAdmin && !old.Admin)
	var salt, hash string
	if byLink {
		t := &User{}
		t.setPass(newID(24))
		salt, hash = t.Salt, t.Hash
	} else if in.Pass != "" {
		need := 6
		if toAdmin {
			need = 8
		}
		if utf8.RuneCountInString(in.Pass) < need {
			return nil, bad("pass", fmt.Sprintf("La contraseña necesita %d caracteres o más.", need))
		}
		t := &User{}
		t.setPass(in.Pass)
		salt, hash = t.Salt, t.Hash
	}
	db.Lock()
	defer db.Unlock()
	for _, u := range db.Users {
		if u.ID != in.ID && strings.EqualFold(u.Name, in.Name) {
			return nil, bad("name", "Ya hay un usuario con ese nombre.")
		}
	}
	u := db.Users[in.ID]
	if in.ID == "" {
		u = &User{ID: newID(6), Created: time.Now(), AudioPref: "es"}
		db.Users[u.ID] = u
	} else if u == nil {
		return nil, apiErr{404, "none", "Ese usuario ya no existe."}
	}
	u.Name = in.Name
	if toAdmin != u.Admin {
		u.Admin = toAdmin
		what := "nombró administrador a " + u.Name
		if !toAdmin {
			what = "quitó de administrador a " + u.Name
		}
		db.event(c.U.Name, devName(&c.D), what, c.IP)
	}
	if u.Admin {
		u.Paused = false
		for _, d := range db.Devices {
			if d.UserID == u.ID {
				d.Approved = true
			}
		}
	} else {
		wasApprove := u.Limits.Approve
		u.Paused, u.Limits = in.Paused, in.Limits
		if wasApprove && !in.Limits.Approve { // ya no hace falta permiso: entran los que esperaban
			for _, d := range db.Devices {
				if d.UserID == u.ID && !d.Blocked {
					d.Approved = true
				}
			}
		}
	}
	if hash != "" {
		u.Salt, u.Hash = salt, hash
		if in.ID != "" { // contraseña nueva: hay que volver a entrar en todos los dispositivos
			dropSessions(func(s *Session) bool { return s.UserID == u.ID && s.Token != c.Token })
		}
		for k, v := range db.Invites { // el enlace que tuviera ya no hace falta
			if v.UserID == u.ID {
				delete(db.Invites, k)
			}
		}
	}
	out := map[string]any{"ok": true, "id": u.ID}
	if byLink {
		out["invite"] = newInvite(u.ID)
	}
	db.touchMain()
	uid, paused := u.ID, u.Paused
	go func() {
		if paused || hash != "" && in.ID != "" {
			stopPlays(func(p *Play) bool { return p.UserID == uid && p.Token != c.Token })
		}
	}()
	return out, nil
}

func adminInvite(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	var in struct {
		User string `json:"user"`
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	db.Lock()
	defer db.Unlock()
	u := db.Users[in.User]
	if u == nil {
		return nil, apiErr{404, "none", "Ese usuario ya no existe."}
	}
	if u.ID == c.U.ID || u.Owner || u.Admin && !c.U.Owner {
		return nil, apiErr{403, "owner", "No puedes crear un enlace para esa cuenta."}
	}
	db.event(c.U.Name, devName(&c.D), "creó un enlace de invitación para "+u.Name, c.IP)
	return map[string]any{"invite": newInvite(u.ID)}, nil
}

func adminUserDel(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	id := r.PathValue("id")
	db.Lock()
	u := db.Users[id]
	if u == nil || u.Owner || u.ID == c.U.ID || u.Admin && !c.U.Owner {
		db.Unlock()
		return nil, bad("admin", "Ese usuario no se puede borrar.")
	}
	delete(db.Users, id)
	for k, d := range db.Devices {
		if d.UserID == id {
			delete(db.Devices, k)
		}
	}
	dropSessions(func(s *Session) bool { return s.UserID == id })
	for k, v := range db.Invites {
		if v.UserID == id {
			delete(db.Invites, k)
		}
	}
	delete(db.Progress, id)
	delete(db.List, id)
	db.touchUse()
	db.Unlock()
	stopPlays(func(p *Play) bool { return p.UserID == id })
	return map[string]any{"ok": true}, nil
}

// mayTouch: los dispositivos de un administrador solo los tocan él y el principal. Con el cerrojo cogido.
func mayTouch(c *Ctx, d *Device) error {
	if u := db.Users[d.UserID]; u != nil && u.Admin && u.ID != c.U.ID && !c.U.Owner {
		return apiErr{403, "owner", "Solo el administrador principal puede cambiar los dispositivos de otro administrador."}
	}
	return nil
}

func adminDevice(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	var in struct {
		Name     *string `json:"name"`
		Approved *bool   `json:"approved"`
		Blocked  *bool   `json:"blocked"`
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	id := r.PathValue("id")
	db.Lock()
	d := db.Devices[id]
	if d == nil {
		db.Unlock()
		return nil, apiErr{404, "none", "Ese dispositivo ya no existe."}
	}
	if err := mayTouch(c, d); err != nil {
		db.Unlock()
		return nil, err
	}
	if in.Name != nil {
		d.Name = clip(*in.Name, 40)
	}
	if in.Approved != nil {
		d.Approved = *in.Approved
	}
	if in.Blocked != nil {
		if d.ID == c.D.ID && *in.Blocked {
			db.Unlock()
			return nil, bad("self", "No puedes bloquear el dispositivo que estás usando.")
		}
		d.Blocked = *in.Blocked
	}
	stop := d.Blocked || !d.Approved
	db.touchMain()
	db.Unlock()
	if stop {
		stopPlays(func(p *Play) bool { return p.DeviceID == id })
	}
	return map[string]any{"ok": true}, nil
}

func adminDeviceDel(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	id := r.PathValue("id")
	if id == c.D.ID {
		return nil, bad("self", "No puedes quitar el dispositivo que estás usando.")
	}
	db.Lock()
	if d := db.Devices[id]; d != nil {
		if err := mayTouch(c, d); err != nil {
			db.Unlock()
			return nil, err
		}
	}
	delete(db.Devices, id)
	dropSessions(func(s *Session) bool { return s.DeviceID == id })
	db.Unlock()
	stopPlays(func(p *Play) bool { return p.DeviceID == id })
	return map[string]any{"ok": true}, nil
}

func adminSettings(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	var in struct {
		Name      *string `json:"name"`
		TMDB      *string `json:"tmdb"`
		RemoteQ   *int    `json:"remoteQuality"`
		Autostart *bool   `json:"autostart"`
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	rescan := false
	if in.TMDB != nil {
		k := strings.TrimSpace(*in.TMDB)
		if k != "" {
			var x struct{}
			if err := tmdbGet(k, "/authentication", nil, &x); err != nil {
				if errors.Is(err, errBadKey) {
					return nil, bad("tmdb", "TMDB no acepta esa clave. Cópiala entera, sin espacios.")
				}
				return nil, bad("tmdb", "No se ha podido comprobar la clave: "+err.Error()+".")
			}
			rescan = true
		}
		*in.TMDB = k
	}
	if in.Autostart != nil {
		if err := setAutostart(*in.Autostart); err != nil {
			return nil, bad("auto", "Windows no ha dejado cambiar el arranque: "+err.Error())
		}
	}
	db.Lock()
	if in.Name != nil {
		if n := clip(*in.Name, 24); n != "" {
			db.Config.Name = n
		}
	}
	if in.TMDB != nil {
		db.Config.TMDBKey = *in.TMDB
		for _, t := range db.Titles {
			if t.TMDB == 0 {
				t.Tried = false
			}
		}
	}
	if in.RemoteQ != nil {
		db.Config.RemoteQuality = *in.RemoteQ
	}
	db.touchMain()
	db.Unlock()
	if rescan {
		startScan()
	}
	return map[string]any{"ok": true}, nil
}

func adminSearch(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	q := r.URL.Query()
	db.RLock()
	key := db.Config.TMDBKey
	db.RUnlock()
	y, _ := strconv.Atoi(q.Get("year"))
	if key == "" {
		return openSearch(q.Get("kind"), q.Get("q"), y)
	}
	hits, err := tmdbSearch(key, q.Get("kind"), q.Get("q"), y)
	if err != nil {
		if errors.Is(err, errNoKey) {
			return nil, bad("tmdb", "Primero pon tu clave de TMDB en Ajustes, General.")
		}
		return nil, bad("tmdb", err.Error())
	}
	out := []map[string]any{}
	for _, h := range hits {
		out = append(out, map[string]any{"id": h.ID, "name": h.name(), "original": h.original(), "year": h.year(), "overview": h.Overview, "poster": imgName(h.Poster)})
	}
	return out, nil
}

func adminMatch(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	var in struct {
		TMDB int    `json:"tmdb"`
		Ref  string `json:"ref"` // Q… de Wikidata o m… de TVmaze
		Kind string `json:"kind"`
		OK   bool   `json:"ok"` // la ficha propuesta era buena
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	db.RLock()
	key := db.Config.TMDBKey
	p := db.Titles[r.PathValue("id")]
	if p == nil {
		db.RUnlock()
		return nil, apiErr{404, "none", "Ese título ya no existe."}
	}
	t := *p
	db.RUnlock()
	if in.OK {
		t.Status = "ok"
		return map[string]any{"id": saveTitle(t)}, nil
	}
	if in.Kind == "movie" || in.Kind == "show" {
		t.Kind = in.Kind
	}
	var err error
	switch n, _ := strconv.Atoi(strings.TrimLeft(in.Ref, "Qm")); {
	case n > 0 && in.Ref[0] == 'Q':
		err = applyOpen(&t, openHit{Q: "Q" + strconv.Itoa(n)})
	case n > 0:
		err = applyOpen(&t, openHit{Maze: n})
	default:
		err = applyTMDB(key, &t, in.TMDB)
	}
	if err != nil {
		return nil, bad("tmdb", err.Error())
	}
	t.Status, t.Locked, t.Tried = "ok", false, true
	id := saveTitle(t)
	fetchEpisodes(key, id)
	return map[string]any{"id": id}, nil
}

func adminTitle(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	var in struct {
		Name     string   `json:"name"`
		Year     int      `json:"year"`
		Overview string   `json:"overview"`
		Genres   []string `json:"genres"`
		Age      int      `json:"age"`
		Cast     []struct {
			Name string `json:"name"`
			Role string `json:"role"`
		} `json:"cast"`
		Directors []string `json:"directors"`
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	if in.Name = clip(in.Name, 200); in.Name == "" {
		return nil, bad("name", "El título no puede quedarse vacío.")
	}
	db.Lock()
	defer db.Unlock()
	t := db.Titles[r.PathValue("id")]
	if t == nil {
		return nil, apiErr{404, "none", "Ese título ya no existe."}
	}
	known := map[string]Credit{} // para que un actor escrito a mano enlace con el que ya existe
	for _, x := range db.Titles {
		for _, l := range [][]Credit{x.Cast, x.Crew} {
			for _, p := range l {
				if k := norm(p.Name); known[k].ID == "" || strings.HasPrefix(known[k].ID, "m-") {
					known[k] = p
				}
			}
		}
	}
	person := func(name, role string) (Credit, bool) {
		name = clip(name, 80)
		k := norm(name)
		if k == "" {
			return Credit{}, false
		}
		if p, ok := known[k]; ok {
			return Credit{ID: p.ID, Name: p.Name, Role: clip(role, 120), Photo: p.Photo, Q: p.Q}, true
		}
		return Credit{ID: "m-" + strings.ReplaceAll(k, " ", "-"), Name: name, Role: clip(role, 120)}, true
	}
	t.Name, t.Year, t.Overview, t.Age = in.Name, in.Year, strings.TrimSpace(in.Overview), in.Age
	t.Genres = nil
	for _, g := range in.Genres {
		if g = clip(g, 40); g != "" {
			t.Genres = append(t.Genres, g)
		}
	}
	t.Cast = nil
	for _, p := range in.Cast {
		if x, ok := person(p.Name, p.Role); ok {
			t.Cast = append(t.Cast, x)
		}
	}
	var crew []Credit
	for _, n := range in.Directors {
		if x, ok := person(n, "Dirección"); ok {
			for _, o := range t.Crew { // conserva "Dirección, guion"
				if o.ID == x.ID && strings.Contains(o.Role, "Dirección") {
					x.Role = o.Role
				}
			}
			crew = append(crew, x)
		}
	}
	for _, o := range t.Crew {
		if !strings.Contains(o.Role, "Dirección") {
			crew = append(crew, o)
		}
	}
	t.Crew, t.Locked = crew, true
	if t.Status != "ok" {
		t.Status = "ok"
	}
	db.touchLib()
	return map[string]any{"ok": true}, nil
}

func adminPoster(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 15<<20))
	if err != nil {
		return nil, bad("big", "La imagen pesa demasiado (máximo 15 MB).")
	}
	_, f, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || f != "jpeg" && f != "png" {
		return nil, bad("img", "La imagen tiene que ser JPG o PNG.")
	}
	db.Lock()
	defer db.Unlock()
	t := db.Titles[r.PathValue("id")]
	if t == nil {
		return nil, apiErr{404, "none", "Ese título ya no existe."}
	}
	n := "u-" + t.ID + "-" + newID(4) + "." + map[string]string{"jpeg": "jpg", "png": "png"}[f]
	if err := os.WriteFile(filepath.Join(db.dir, "imagenes", n), b, 0o600); err != nil {
		return nil, err
	}
	if strings.HasPrefix(t.Poster, "u-") {
		os.Remove(filepath.Join(db.dir, "imagenes", t.Poster))
	}
	t.Poster = n
	db.touchLib()
	return map[string]any{"poster": n}, nil
}
