package main

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Fichas sin configurar nada: Wikidata y Wikipedia para las películas, y además TVmaze para las series.
// Son bases de datos abiertas, sin clave. Si hay clave de TMDB, manda TMDB, que es más completa.

var (
	wdAPI   = envOr("BYCINE_WD", "https://www.wikidata.org/w/api.php")
	wpAPI   = envOr("BYCINE_WP", "https://%s.wikipedia.org/w/api.php")
	mazeAPI = envOr("BYCINE_MAZE", "https://api.tvmaze.com")
)

// openUA identifica al programa, como piden Wikimedia y TVmaze.
const openUA = "ByCine/" + version + " (https://github.com/ByAlvaroo/ByCine)"

var errNoNet = errors.New("no hay conexión con las bases de datos de cine")

// pace reparte las peticiones para no abusar: como mucho una cada cierto tiempo.
type pace struct {
	sync.Mutex
	gap  time.Duration
	next time.Time
}

func (p *pace) wait() {
	p.Lock()
	now := time.Now()
	at := p.next
	if at.Before(now) {
		at = now
	}
	p.next = at.Add(p.gap)
	p.Unlock()
	time.Sleep(time.Until(at))
}

func (p *pace) hold(d time.Duration) {
	p.Lock()
	if t := time.Now().Add(d); t.After(p.next) {
		p.next = t
	}
	p.Unlock()
}

var wikiPace, mazePace = &pace{gap: 120 * time.Millisecond}, &pace{gap: 550 * time.Millisecond}

func openGet(p *pace, u string, out any) error {
	for try := 0; ; try++ {
		p.wait()
		req, err := http.NewRequest("GET", u, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", openUA)
		req.Header.Set("Accept", "application/json")
		res, err := webCli.Do(req)
		if err != nil {
			if try < 2 {
				time.Sleep(time.Second)
				continue
			}
			return errNoNet
		}
		b, _ := io.ReadAll(io.LimitReader(res.Body, 32<<20))
		res.Body.Close()
		switch {
		case res.StatusCode == 200:
			return json.Unmarshal(b, out)
		case (res.StatusCode == 429 || res.StatusCode >= 500) && try < 4:
			w, _ := strconv.Atoi(res.Header.Get("Retry-After"))
			p.hold(time.Duration(min(max(w, 2<<try), 60)) * time.Second)
		case res.StatusCode == 404:
			return os.ErrNotExist
		default:
			return errNoNet
		}
	}
}

func wikiGet(api string, q url.Values, out any) error {
	q.Set("format", "json")
	q.Set("formatversion", "2")
	return openGet(wikiPace, api+"?"+q.Encode(), out)
}

// ---------- Wikidata ----------

type wdText struct {
	Value string `json:"value"`
}
type wdEntity struct {
	ID     string              `json:"id"`
	Labels map[string]wdText   `json:"labels"`
	Descs  map[string]wdText   `json:"descriptions"`
	Alias  map[string][]wdText `json:"aliases"`
	Sites  map[string]struct {
		Title string `json:"title"`
	} `json:"sitelinks"`
}

func pick(m map[string]wdText) string {
	for _, l := range []string{"es", "mul", "en"} {
		if v := m[l].Value; v != "" {
			return v
		}
	}
	return ""
}

type wdSnak struct {
	Data struct {
		Value json.RawMessage `json:"value"`
	} `json:"datavalue"`
}
type wdClaim struct {
	Main wdSnak              `json:"mainsnak"`
	Rank string              `json:"rank"`
	Qual map[string][]wdSnak `json:"qualifiers"`
}

func (s wdSnak) item() string {
	var v struct {
		ID string `json:"id"`
	}
	json.Unmarshal(s.Data.Value, &v)
	return v.ID
}
func (s wdSnak) text() string {
	var v string
	json.Unmarshal(s.Data.Value, &v)
	return v
}

// date devuelve AAAA-MM-DD, con ceros en lo que no se sabe.
func (s wdSnak) date() string {
	var v struct {
		Time string `json:"time"`
	}
	json.Unmarshal(s.Data.Value, &v)
	if len(v.Time) < 11 || v.Time[0] != '+' {
		return ""
	}
	return v.Time[1:11]
}

type wdClaims map[string][]wdClaim

func (c wdClaims) items(p string) []string {
	out := []string{}
	for _, x := range c[p] {
		if id := x.Main.item(); id != "" && x.Rank != "deprecated" {
			out = append(out, id)
		}
	}
	return out
}
func (c wdClaims) first(p string) string {
	for _, x := range c[p] {
		if v := x.Main.text(); v != "" && x.Rank != "deprecated" {
			return v
		}
	}
	return ""
}
func (c wdClaims) minDate(p string) string {
	best := ""
	for _, x := range c[p] {
		if d := x.Main.date(); d != "" && (best == "" || d < best) {
			best = d
		}
	}
	return best
}

func wdSearch(q string, limit int) ([]string, error) {
	var r struct {
		Query struct {
			Search []struct {
				Title string `json:"title"`
			} `json:"search"`
		} `json:"query"`
	}
	err := wikiGet(wdAPI, url.Values{"action": {"query"}, "list": {"search"}, "srsearch": {q}, "srlimit": {strconv.Itoa(limit)}, "srprop": {""}}, &r)
	out := []string{}
	for _, x := range r.Query.Search {
		if strings.HasPrefix(x.Title, "Q") {
			out = append(out, x.Title)
		}
	}
	return out, err
}

func wdEntities(ids []string, props string) (map[string]wdEntity, error) {
	out := map[string]wdEntity{}
	for len(ids) > 0 {
		n := min(len(ids), 50)
		var r struct {
			Entities map[string]wdEntity `json:"entities"`
		}
		if err := wikiGet(wdAPI, url.Values{"action": {"wbgetentities"}, "ids": {strings.Join(ids[:n], "|")}, "props": {props}, "languages": {"es|en|mul"}, "sitefilter": {"eswiki|enwiki"}}, &r); err != nil {
			return out, err
		}
		for k, v := range r.Entities {
			out[k] = v
		}
		ids = ids[n:]
	}
	return out, nil
}

func wdGetClaims(id, prop string) (wdClaims, error) {
	q := url.Values{"action": {"wbgetclaims"}, "entity": {id}, "props": {""}}
	if prop != "" {
		q.Set("property", prop)
	}
	var r struct {
		Claims wdClaims `json:"claims"`
	}
	err := wikiGet(wdAPI, q, &r)
	return r.Claims, err
}

type wikiImg struct {
	Source string `json:"source"`
	W      int    `json:"width"`
	H      int    `json:"height"`
}

// pageImages devuelve la imagen principal de varias páginas, por título.
func pageImages(api string, titles []string, size int, license string) map[string]wikiImg {
	out := map[string]wikiImg{}
	for len(titles) > 0 {
		n := min(len(titles), 50)
		var r struct {
			Query struct {
				Norm []struct {
					From string `json:"from"`
					To   string `json:"to"`
				} `json:"normalized"`
				Pages []struct {
					Title    string  `json:"title"`
					Thumb    wikiImg `json:"thumbnail"`
					Original wikiImg `json:"original"`
				} `json:"pages"`
			} `json:"query"`
		}
		q := url.Values{"action": {"query"}, "prop": {"pageimages"}, "piprop": {"thumbnail|original"}, "pithumbsize": {strconv.Itoa(size)}, "pilimit": {"50"}, "titles": {strings.Join(titles[:n], "|")}}
		if license != "" {
			q.Set("pilicense", license)
		}
		if wikiGet(api, q, &r) == nil {
			back := map[string]string{}
			for _, x := range r.Query.Norm {
				back[x.To] = x.From
			}
			for _, p := range r.Query.Pages {
				im := p.Thumb
				if im.Source == "" {
					im = p.Original
				}
				if im.Source == "" {
					continue
				}
				out[p.Title] = im
				if f := back[p.Title]; f != "" {
					out[f] = im
				}
			}
		}
		titles = titles[n:]
	}
	return out
}

// ---------- Encontrar la ficha ----------

type openHit struct {
	Q        string
	Maze     int
	Name     string
	Original string
	Year     int
	Desc     string
	Es, En   string // artículo en cada Wikipedia
	score    float64
}

var reInYear = regexp.MustCompile(`\b(?:19|20)\d\d\b`)
var reClean = regexp.MustCompile(`[^\p{L}\p{N}' ]+`)

func openCandidates(kind, name string, year int) ([]openHit, error) {
	plain := strings.Join(strings.Fields(reClean.ReplaceAllString(name, " ")), " ")
	if plain == "" {
		return nil, nil
	}
	// Solo lo que Wikidata tiene catalogado como película o como serie.
	filters := []string{"haswbstatement:P4947", "haswbstatement:P31=Q11424"}
	if kind == "show" {
		filters = []string{"haswbstatement:P8600", "haswbstatement:P4983"}
	}
	seen := map[string]bool{}
	ids := []string{}
	add := func(q string) error {
		l, err := wdSearch(q, 12)
		for _, x := range l {
			if !seen[x] {
				seen[x] = true
				ids = append(ids, x)
			}
		}
		return err
	}
	for _, f := range filters {
		if year > 0 {
			if err := add(fmt.Sprintf("%s %d %s", plain, year, f)); err != nil {
				return nil, err
			}
		}
		if err := add(plain + " " + f); err != nil {
			return nil, err
		}
		if len(ids) > 0 {
			break
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	es, err := wdEntities(ids, "labels|aliases|descriptions|sitelinks")
	if err != nil {
		return nil, err
	}
	out := []openHit{}
	for i, id := range ids {
		e, ok := es[id]
		if !ok {
			continue
		}
		h := openHit{Q: id, Name: pick(e.Labels), Original: e.Labels["en"].Value, Desc: e.Descs["es"].Value, Es: e.Sites["eswiki"].Title, En: e.Sites["enwiki"].Title}
		if h.Desc == "" {
			h.Desc = e.Descs["en"].Value
		}
		sim, alias := 0.0, ""
		for _, v := range e.Labels {
			sim = math.Max(sim, similar(name, v.Value))
		}
		for l, vs := range e.Alias {
			for _, v := range vs {
				if s := similar(name, v.Value) - 0.02; s > sim {
					sim = s
					if l == "es" && s > 0.9 {
						alias = v.Value // el título con el que se conoce aquí
					}
				}
			}
		}
		if alias != "" {
			h.Name = alias
		}
		for _, d := range []string{e.Descs["en"].Value, e.Descs["es"].Value} {
			if y := reInYear.FindString(d); y != "" && h.Year == 0 {
				h.Year, _ = strconv.Atoi(y)
			}
		}
		h.score = 0.75*sim - float64(i)*0.004
		if h.Es != "" {
			h.score += 0.03
		}
		if h.En != "" {
			h.score += 0.02
		}
		out = append(out, h)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	for i := range out { // el año que falte solo se pide para los que pueden ser
		if out[i].Year == 0 && i < 4 && out[i].score > 0.45 {
			for _, p := range []string{"P577", "P580"} {
				if c, err := wdGetClaims(out[i].Q, p); err == nil && c.minDate(p) != "" {
					out[i].Year = yearOf(c.minDate(p))
					break
				}
			}
		}
		switch y := out[i].Year; {
		case year == 0 || y == 0:
			out[i].score += 0.12
		case y == year:
			out[i].score += 0.25
		case y == year-1 || y == year+1:
			out[i].score += 0.15
		default:
			out[i].score -= 0.2
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	return out, nil
}

func openMatch(kind, name string, year int) (best openHit, err error) {
	tries := []string{name}
	if year > 0 { // el "año" podía ser parte del título
		tries = append(tries, fmt.Sprintf("%s %d", name, year))
	}
	if i := strings.IndexAny(name, "-:"); i > 3 {
		tries = append(tries, strings.TrimSpace(name[i+1:]), strings.TrimSpace(name[:i]))
	}
	for i, t := range tries {
		y := year
		if i == 1 && year > 0 {
			y = 0
		}
		l, e := openCandidates(kind, t, y)
		if e != nil {
			return best, e
		}
		if len(l) > 0 {
			if s := similar(name, l[0].Name); i > 0 && s < 0.5 && !(i == 1 && year > 0) {
				l[0].score -= 0.15 // búsqueda recortada: no fiarse tanto
			}
			if l[0].score > best.score {
				best = l[0]
			}
		}
		if best.score >= 0.85 {
			return best, nil
		}
	}
	if kind == "show" && best.score < 0.8 {
		if m, e := mazeFind(name, year); e == nil && m.score > best.score {
			best = m
		}
	}
	return best, nil
}

// ---------- TVmaze ----------

type mazeImg struct {
	Medium   string `json:"medium"`
	Original string `json:"original"`
}
type mazePerson struct {
	Name  string   `json:"name"`
	Image *mazeImg `json:"image"`
}
type mazeShow struct {
	ID        int      `json:"id"`
	Name      string   `json:"name"`
	Genres    []string `json:"genres"`
	Type      string   `json:"type"`
	Runtime   int      `json:"averageRuntime"`
	Premiered string   `json:"premiered"`
	Rating    struct {
		Average float64 `json:"average"`
	} `json:"rating"`
	Externals struct {
		IMDB string `json:"imdb"`
	} `json:"externals"`
	Image    *mazeImg `json:"image"`
	Summary  string   `json:"summary"`
	Embedded struct {
		Cast []struct {
			Person    mazePerson `json:"person"`
			Character struct {
				Name string `json:"name"`
			} `json:"character"`
		} `json:"cast"`
		Crew []struct {
			Type   string     `json:"type"`
			Person mazePerson `json:"person"`
		} `json:"crew"`
		Seasons []struct {
			N       int      `json:"number"`
			Name    string   `json:"name"`
			Summary string   `json:"summary"`
			Image   *mazeImg `json:"image"`
		} `json:"seasons"`
		Images []struct {
			Type string                          `json:"type"`
			Main bool                            `json:"main"`
			Res  map[string]struct{ URL string } `json:"resolutions"`
		} `json:"images"`
	} `json:"_embedded"`
}

var reTag = regexp.MustCompile(`<[^>]+>`)

func plainHTML(s string) string {
	return strings.TrimSpace(strings.Join(strings.Fields(html.UnescapeString(reTag.ReplaceAllString(s, " "))), " "))
}

func mazeFind(name string, year int) (best openHit, err error) {
	var r []struct {
		Show mazeShow `json:"show"`
	}
	if err = openGet(mazePace, mazeAPI+"/search/shows?q="+url.QueryEscape(name), &r); err != nil {
		return
	}
	for i, x := range r {
		y := yearOf(x.Show.Premiered)
		s := 0.75*similar(name, x.Show.Name) - float64(i)*0.004
		switch {
		case year == 0 || y == 0:
			s += 0.12
		case y == year:
			s += 0.25
		case y == year-1 || y == year+1:
			s += 0.15
		default:
			s -= 0.2
		}
		if s > best.score {
			best = openHit{Maze: x.Show.ID, Name: x.Show.Name, Original: x.Show.Name, Year: y, Desc: plainHTML(x.Show.Summary), score: s}
			if im := x.Show.Externals.IMDB; im != "" {
				best.Desc = "" // se completa con Wikidata al traer la ficha
				if l, e := wdSearch("haswbstatement:P345="+im, 1); e == nil && len(l) == 1 {
					best.Q = l[0]
				}
			}
		}
	}
	return
}

// ---------- Traer la ficha ----------

// personID identifica a alguien por su nombre: así un actor es el mismo en una película y en una serie.
func personID(name string) string {
	h := sha1.Sum([]byte(norm(name)))
	return fmt.Sprintf("n%x", h[:8])
}

var genreOpen = []struct{ in, out string }{{"ciencia ficcion", "Ciencia ficción"}, {"science fiction", "Ciencia ficción"}, {"accion", "Acción"}, {"action", "Acción"}, {"superheroe", "Acción"}, {"artes marciales", "Acción"},
	{"aventura", "Aventura"}, {"adventure", "Aventura"}, {"fantas", "Fantasía"}, {"fantasy", "Fantasía"}, {"comedia", "Comedia"}, {"comedy", "Comedia"}, {"humor", "Comedia"}, {"drama", "Drama"}, {"medical", "Drama"},
	{"romantic", "Romance"}, {"romance", "Romance"}, {"terror", "Terror"}, {"horror", "Terror"}, {"suspens", "Suspense"}, {"thriller", "Suspense"}, {"misterio", "Misterio"}, {"mystery", "Misterio"},
	{"crimen", "Crimen"}, {"criminal", "Crimen"}, {"crime", "Crimen"}, {"policia", "Crimen"}, {"gangster", "Crimen"}, {"atraco", "Crimen"}, {"robo", "Crimen"}, {"animacion", "Animación"}, {"anime", "Animación"}, {"animated", "Animación"},
	{"familia", "Familia"}, {"family", "Familia"}, {"infantil", "Infantil"}, {"children", "Infantil"}, {"histor", "Historia"}, {"history", "Historia"}, {"belic", "Bélica"}, {"guerra", "Bélica"}, {"war", "Bélica"},
	{"western", "Western"}, {"musical", "Música"}, {"music", "Música"}, {"documental", "Documental"}, {"documentary", "Documental"}, {"deporte", "Deporte"}, {"sports", "Deporte"}, {"espia", "Espionaje"}, {"espionage", "Espionaje"}, {"reality", "Telerrealidad"}}

func (t *Title) addGenre(raw string) {
	n := norm(raw)
	for _, g := range genreOpen {
		if n == g.in || len(g.in) > 3 && strings.Contains(n, g.in) {
			for _, x := range t.Genres {
				if x == g.out {
					return
				}
			}
			if len(t.Genres) < 5 {
				t.Genres = append(t.Genres, g.out)
			}
			return
		}
	}
}

func (t *Title) addCrew(name, job, q, photo string) {
	id := personID(name)
	for i, c := range t.Crew {
		if c.ID == id {
			if !strings.Contains(strings.ToLower(c.Role), strings.ToLower(job)) {
				t.Crew[i].Role += ", " + strings.ToLower(job)
			}
			return
		}
	}
	if len(t.Crew) < 14 {
		t.Crew = append(t.Crew, Credit{ID: id, Name: name, Role: job, Photo: photo, Q: q})
	}
}

// applyOpen rellena el título con Wikidata, Wikipedia y TVmaze. Se llama sin cerrojo.
func applyOpen(t *Title, h openHit) error {
	var c wdClaims
	var err error
	if h.Q != "" {
		if c, err = wdGetClaims(h.Q, ""); err != nil {
			return err
		}
		if h.Name == "" || h.Es == "" && h.En == "" {
			if e, err := wdEntities([]string{h.Q}, "labels|sitelinks"); err == nil {
				x := e[h.Q]
				h.Es, h.En = x.Sites["eswiki"].Title, x.Sites["enwiki"].Title
				if n := x.Labels["es"].Value; n != "" && (h.Maze > 0 || h.Name == "") {
					h.Name = n
				}
				if h.Name == "" {
					h.Name = pick(x.Labels)
				}
				if h.Original == "" {
					h.Original = x.Labels["en"].Value
				}
			}
		}
	}
	show := t.Kind == "show"
	if show && h.Maze == 0 {
		h.Maze, _ = strconv.Atoi(c.first("P8600"))
	}
	var m mazeShow
	if show && h.Maze > 0 {
		if err := openGet(mazePace, fmt.Sprintf("%s/shows/%d?embed[]=cast&embed[]=crew&embed[]=seasons&embed[]=images", mazeAPI, h.Maze), &m); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if h.Name == "" {
		h.Name = m.Name
	}
	if h.Name == "" {
		return errors.New("esa ficha está vacía")
	}

	// Nombres de todo lo que se menciona: personas, personajes, géneros, países y edades.
	crewP := []struct{ p, job string }{{"P170", "Creación"}, {"P57", "Dirección"}, {"P58", "Guion"}, {"P86", "Música"}, {"P344", "Fotografía"}}
	type actor struct{ q, char, charQ string }
	cast := []actor{}
	for _, x := range c["P161"] {
		if a := (actor{q: x.Main.item()}); a.q != "" && x.Rank != "deprecated" && len(cast) < 30 {
			if v := x.Qual["P4633"]; len(v) > 0 {
				a.char = v[0].text()
			}
			if v := x.Qual["P453"]; len(v) > 0 {
				a.charQ = v[0].item()
			}
			cast = append(cast, a)
		}
	}
	need, people := map[string]bool{}, map[string]bool{}
	for _, a := range cast {
		need[a.q], people[a.q] = true, true
		if a.charQ != "" {
			need[a.charQ] = true
		}
	}
	for _, x := range crewP {
		for i, id := range c.items(x.p) {
			if i < 4 {
				need[id], people[id] = true, true
			}
		}
	}
	for _, p := range []string{"P136", "P31", "P495", "P3306", "P1657", "P1981"} {
		for _, id := range c.items(p) {
			need[id] = true
		}
	}
	list := func(m map[string]bool) []string {
		l := []string{}
		for k := range m {
			l = append(l, k)
		}
		sort.Strings(l)
		return l
	}
	ents := map[string]wdEntity{}
	photos := map[string]wikiImg{}
	if len(need) > 0 {
		if ents, err = wdEntities(list(need), "labels"); err != nil {
			return err
		}
		photos = pageImages(wdAPI, list(people), 500, "")
	}
	label := func(q string) string { return pick(ents[q].Labels) }
	photo := func(q string) string { return extName(photos[q].Source) }

	t.Wiki, t.Maze, t.TMDB = h.Q, h.Maze, 0
	if t.Wiki == "" {
		t.Wiki = fmt.Sprintf("m%d", h.Maze)
	}
	t.Hint, _ = strconv.Atoi(c.first(map[bool]string{true: "P4983", false: "P4947"}[show]))
	t.Name, t.Original, t.Year = h.Name, h.Original, h.Year
	for _, p := range []string{"P577", "P580"} {
		if y := yearOf(c.minDate(p)); y > 0 && (t.Year == 0 || p == "P577" && !show) {
			t.Year = y
		}
	}
	if y := yearOf(m.Premiered); y > 0 {
		t.Year = y
	}
	if m.Name != "" {
		t.Original = m.Name
	}
	if norm(t.Original) == norm(t.Name) {
		t.Original = ""
	}

	t.Genres, t.Tagline, t.Backdrop, t.Country, t.Runtime = nil, "", "", nil, m.Runtime
	for _, id := range append(c.items("P136"), c.items("P31")...) {
		t.addGenre(label(id))
	}
	for _, g := range m.Genres {
		t.addGenre(g)
	}
	if m.Type == "Documentary" || m.Type == "Reality" || m.Type == "Animation" {
		t.addGenre(m.Type)
	}
	for _, id := range c.items("P495") {
		if n := label(id); n != "" && len(t.Country) < 4 {
			t.Country = append(t.Country, n)
		}
	}
	for _, x := range c["P2047"] {
		var v struct{ Amount, Unit string }
		json.Unmarshal(x.Main.Data.Value, &v)
		n, _ := strconv.ParseFloat(strings.TrimPrefix(v.Amount, "+"), 64)
		switch {
		case strings.HasSuffix(v.Unit, "/Q11574"): // segundos
			n /= 60
		case strings.HasSuffix(v.Unit, "/Q25235"): // horas
			n *= 60
		}
		if n > 0 && n < 900 && t.Runtime == 0 {
			t.Runtime = int(n + 0.5)
		}
	}
	t.Rating, t.Age = math.Round(m.Rating.Average*10)/10, -1
	for _, a := range []struct{ p, c string }{{"P3306", "ES"}, {"P1981", "DE"}, {"P1657", "US"}} {
		for _, id := range c.items(a.p) {
			l := label(id)
			if a.p == "P3306" && strings.Contains(norm(l), "todos los publicos") {
				l = "APTA"
			}
			if v, ok := ageOf(a.c, l); ok && t.Age < 0 {
				t.Age = v
			}
		}
	}

	// Reparto: en las series, el de TVmaze, que trae personajes y fotos; lo demás, de Wikidata.
	t.Cast, t.Crew = nil, nil
	qOf := map[string]string{}
	for q := range people {
		qOf[personID(label(q))] = q
	}
	dup := map[string]bool{}
	for _, x := range m.Embedded.Cast {
		id := personID(x.Person.Name)
		if dup[id] || len(t.Cast) >= 40 {
			continue
		}
		dup[id] = true
		cr := Credit{ID: id, Name: x.Person.Name, Role: x.Character.Name, Q: qOf[id]}
		if x.Person.Image != nil {
			cr.Photo = extName(x.Person.Image.Medium)
		}
		t.Cast = append(t.Cast, cr)
	}
	for _, a := range cast {
		n := label(a.q)
		id := personID(n)
		if n == "" || dup[id] || len(m.Embedded.Cast) > 0 && len(t.Cast) >= 20 {
			continue
		}
		dup[id] = true
		if a.char == "" {
			a.char = label(a.charQ)
		}
		t.Cast = append(t.Cast, Credit{ID: id, Name: n, Role: a.char, Photo: photo(a.q), Q: a.q})
	}
	for _, x := range crewP {
		if show && x.job == "Dirección" && len(c.items(x.p)) > 3 {
			continue
		}
		for i, id := range c.items(x.p) {
			if n := label(id); n != "" && i < 4 {
				t.addCrew(n, x.job, id, photo(id))
			}
		}
	}
	for _, x := range m.Embedded.Crew {
		job := map[string]string{"Creator": "Creación", "Director": "Dirección", "Writer": "Guion", "Music": "Música", "Director Of Photography": "Fotografía"}[x.Type]
		if job == "" {
			continue
		}
		ph := ""
		if x.Person.Image != nil {
			ph = extName(x.Person.Image.Medium)
		}
		t.addCrew(x.Person.Name, job, qOf[personID(x.Person.Name)], ph)
	}

	t.Overview = plot("es", h.Es)
	if t.Overview == "" && m.Summary != "" {
		t.Overview = plainHTML(m.Summary)
	}
	if t.Overview == "" {
		t.Overview = plot("en", h.En)
	}

	if !strings.HasPrefix(t.Poster, "u-") {
		t.Poster = ""
		if m.Image != nil {
			t.Poster = extName(m.Image.Original)
		}
		for _, x := range []struct{ lang, title string }{{"en", h.En}, {"es", h.Es}} {
			if t.Poster != "" || x.title == "" {
				continue
			}
			im := pageImages(fmt.Sprintf(wpAPI, x.lang), []string{x.title}, 1000, "any")[x.title]
			if im.H > im.W*11/10 { // un cartel es vertical; lo demás suele ser un logotipo o una foto
				t.Poster = extName(im.Source)
			}
		}
	}
	for _, main := range []bool{true, false} {
		for _, x := range m.Embedded.Images {
			if x.Type == "background" && t.Backdrop == "" && (x.Main || !main) {
				t.Backdrop = extName(x.Res["original"].URL)
			}
		}
	}
	if show {
		t.Seasons = map[string]*Season{}
		for _, s := range m.Embedded.Seasons {
			po := ""
			if s.Image != nil {
				po = extName(s.Image.Original)
			}
			t.Seasons[strconv.Itoa(s.N)] = &Season{s.Name, "", po}
		}
	}
	return nil
}

var reHead = regexp.MustCompile(`(?m)^(={2,5}) *(.+?) *={2,5} *$`)
var rePlot = regexp.MustCompile(`(?i)^(argumento|sinopsis|trama|premisa|resumen|historia|plot|premise|synopsis)\b`)

// plot saca la sinopsis de un artículo de Wikipedia, o su presentación si no la tiene.
func plot(lang, title string) string {
	if title == "" {
		return ""
	}
	var r struct {
		Query struct {
			Pages []struct {
				Extract string `json:"extract"`
			} `json:"pages"`
		} `json:"query"`
	}
	if wikiGet(fmt.Sprintf(wpAPI, lang), url.Values{"action": {"query"}, "prop": {"extracts"}, "explaintext": {"1"}, "exsectionformat": {"wiki"}, "redirects": {"1"}, "titles": {title}}, &r) != nil || len(r.Query.Pages) == 0 {
		return ""
	}
	return plotOf(r.Query.Pages[0].Extract)
}

func plotOf(x string) string {
	heads := reHead.FindAllStringSubmatchIndex(x, -1)
	for i, h := range heads {
		if !rePlot.MatchString(x[h[4]:h[5]]) {
			continue
		}
		for j := i; j < len(heads) && j < i+4; j++ { // si empieza por un apartado, vale el texto de dentro
			if j > i && heads[j][3]-heads[j][2] <= h[3]-h[2] {
				break
			}
			end := len(x)
			if j+1 < len(heads) {
				end = heads[j+1][0]
			}
			if s := sentences(x[heads[j][1]:end], 620); len(s) > 80 {
				return s
			}
		}
	}
	end := len(x)
	if len(heads) > 0 {
		end = heads[0][0]
	}
	return sentences(x[:end], 480)
}

var reRef = regexp.MustCompile(`\[[^\]]{1,12}\]|\x{200b}`)

// sentences recorta por frases enteras.
func sentences(s string, limit int) string {
	s = strings.Join(strings.Fields(reRef.ReplaceAllString(s, "")), " ")
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	cut := 0
	for i := 0; i < limit; i++ {
		if (r[i] == '.' || r[i] == '!' || r[i] == '?') && i+2 < len(r) && r[i+1] == ' ' && (r[i+2] >= 'A' && r[i+2] <= 'Z' || r[i+2] > 127) && i > 40 && !(i > 1 && (r[i-2] == ' ' || r[i-2] == '.')) {
			cut = i + 1
		}
	}
	if cut > 0 {
		return string(r[:cut])
	}
	w := limit
	for w > 0 && r[w] != ' ' {
		w--
	}
	return string(r[:w]) + "…"
}

type mazeEpisode struct {
	S     int      `json:"season"`
	N     int      `json:"number"`
	Name  string   `json:"name"`
	Image *mazeImg `json:"image"`
}

var rePlainEp = regexp.MustCompile(`(?i)^(episode|episodio|capítulo|capitulo|chapter) *#?\d+$`)

func openEpisodes(titleID string, maze int) {
	var l []mazeEpisode
	if openGet(mazePace, fmt.Sprintf("%s/shows/%d/episodes", mazeAPI, maze), &l) != nil {
		return
	}
	m := map[string]mazeEpisode{}
	for _, e := range l {
		m[fmt.Sprint(e.S, "x", e.N)] = e
	}
	names := map[string][2]string{}
	for k, e := range m {
		n, st := e.Name, ""
		if rePlainEp.MatchString(n) {
			n = ""
		}
		if e.Image != nil {
			st = e.Image.Original
		}
		names[k] = [2]string{n, st}
	}
	db.Lock()
	defer db.Unlock()
	for _, f := range db.Files {
		if v, ok := names[fmt.Sprint(f.Season, "x", f.Episode)]; ok && f.TitleID == titleID {
			f.EpName, f.EpText, f.Still = v[0], "", extNameLocked(v[1])
		}
	}
	db.touchLib()
}

// openSearch es la búsqueda a mano del administrador cuando no hay clave de TMDB.
func openSearch(kind, name string, year int) (any, error) {
	l, err := openCandidates(kind, name, year)
	if err != nil {
		return nil, bad("tmdb", "Ahora mismo "+err.Error()+".")
	}
	if len(l) == 0 && kind == "show" {
		if m, err := mazeFind(name, year); err == nil && m.score > 0 {
			l = append(l, m)
		}
	}
	arts := []string{}
	for i, h := range l {
		if i < 10 && h.En != "" {
			arts = append(arts, h.En)
		}
	}
	pics := map[string]wikiImg{}
	if len(arts) > 0 {
		pics = pageImages(fmt.Sprintf(wpAPI, "en"), arts, 500, "any")
	}
	out := []map[string]any{}
	for i, h := range l {
		if i >= 10 {
			break
		}
		ref := h.Q
		if ref == "" {
			ref = "m" + strconv.Itoa(h.Maze)
		}
		po := ""
		if im := pics[h.En]; im.H > im.W*11/10 {
			po = extName(im.Source)
		}
		out = append(out, map[string]any{"ref": ref, "name": h.Name, "original": h.Original, "year": h.Year, "overview": h.Desc, "poster": po})
	}
	return out, nil
}

// ---------- Personas ----------

func openPerson(id, name, q string) (*Person, error) {
	if q == "" {
		l, err := wdSearch(strings.Join(strings.Fields(reClean.ReplaceAllString(name, " ")), " ")+" haswbstatement:P31=Q5 haswbstatement:P4985", 5)
		if err != nil {
			return nil, err
		}
		es, err := wdEntities(l, "labels|aliases")
		if err != nil {
			return nil, err
		}
		for _, x := range l {
			for _, v := range es[x].Labels {
				if q == "" && norm(v.Value) == norm(name) {
					q = x
				}
			}
		}
	}
	p := &Person{ID: id, Name: name, Fetched: time.Now()}
	if q == "" {
		return p, nil
	}
	es, err := wdEntities([]string{q}, "labels|sitelinks")
	if err != nil {
		return nil, err
	}
	c, err := wdGetClaims(q, "")
	if err != nil {
		return nil, err
	}
	p.Birthday, p.Deathday = fullDate(c.minDate("P569")), fullDate(c.minDate("P570"))
	if pl := c.items("P19"); len(pl) > 0 {
		if e, err := wdEntities(pl[:1], "labels"); err == nil {
			p.Place = pick(e[pl[0]].Labels)
		}
	}
	p.Photo = extName(pageImages(wdAPI, []string{q}, 960, "")[q].Source)
	if t := es[q].Sites["eswiki"].Title; t != "" {
		p.Bio = intro("es", t)
	}
	if p.Bio == "" {
		p.Bio = intro("en", es[q].Sites["enwiki"].Title)
	}
	// Filmografía: lo que en Wikidata la nombra en el reparto o en la dirección.
	seen := map[string]bool{}
	for _, x := range []struct{ prop, kind, filter, role string }{{"P161", "movie", "P4947", ""}, {"P161", "show", "P4983", ""}, {"P57", "movie", "P4947", "Dirección"}, {"P170", "show", "P4983", "Creación"}} {
		ids, err := wdSearch(fmt.Sprintf("haswbstatement:%s=%s haswbstatement:%s", x.prop, q, x.filter), 50)
		if err != nil || len(ids) == 0 {
			continue
		}
		fs, err := wdEntities(ids, "labels|descriptions|sitelinks")
		if err != nil {
			continue
		}
		for _, i := range ids {
			e := fs[i]
			n, _ := strconv.Atoi(strings.TrimPrefix(i, "Q"))
			if seen[i] || pick(e.Labels) == "" || n == 0 {
				continue
			}
			seen[i] = true
			f := Film{TMDB: -n, Kind: x.kind, Name: pick(e.Labels), Role: x.role, Votes: len(e.Sites) * 100}
			for _, d := range []string{e.Descs["en"].Value, e.Descs["es"].Value} {
				if y := reInYear.FindString(d); y != "" && f.Year == 0 {
					f.Year, _ = strconv.Atoi(y)
				}
			}
			p.Films = append(p.Films, f)
		}
	}
	sort.SliceStable(p.Films, func(i, j int) bool { return p.Films[i].Year > p.Films[j].Year })
	return p, nil
}

func fullDate(d string) string {
	if strings.HasSuffix(d, "-00") {
		return "" // solo se sabe el año
	}
	return d
}

func intro(lang, title string) string {
	if title == "" {
		return ""
	}
	var r struct {
		Query struct {
			Pages []struct {
				Extract string `json:"extract"`
			} `json:"pages"`
		} `json:"query"`
	}
	if wikiGet(fmt.Sprintf(wpAPI, lang), url.Values{"action": {"query"}, "prop": {"extracts"}, "explaintext": {"1"}, "exintro": {"1"}, "redirects": {"1"}, "titles": {title}}, &r) != nil || len(r.Query.Pages) == 0 {
		return ""
	}
	return sentences(r.Query.Pages[0].Extract, 900)
}

// ---------- Imágenes de fuera de TMDB ----------

var extHosts = map[string]bool{"upload.wikimedia.org": true, "thumb.wikimedia.org": true, "static.tvmaze.com": true}

// extName apunta de dónde sale una imagen y devuelve el nombre con el que se pide.
func extName(u string) string {
	db.Lock()
	defer db.Unlock()
	return extNameLocked(u)
}

func extNameLocked(u string) string {
	if i := strings.IndexByte(u, '?'); i > 0 {
		u = u[:i]
	}
	p, err := url.Parse(u)
	if err != nil || u == "" || !(p.Scheme == "https" && extHosts[p.Hostname()] || os.Getenv("BYCINE_WD") != "") {
		return ""
	}
	switch strings.ToLower(filepath.Ext(p.Path)) {
	case ".jpg", ".jpeg", ".png", ".webp":
	default:
		return ""
	}
	h := sha1.Sum([]byte(u))
	n := fmt.Sprintf("x%x.jpg", h[:12])
	if db.Imgs[n] != u {
		db.Imgs[n] = u
		db.dirty[1] = true
	}
	return n
}

var extSem = make(chan struct{}, 6)

func extImage(size, name, u string) (string, error) {
	dir := filepath.Join(db.dir, "imagenes")
	out, orig := filepath.Join(dir, size+"-"+name), filepath.Join(dir, "o-"+name)
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	extSem <- struct{}{}
	defer func() { <-extSem }()
	if _, err := os.Stat(orig); err != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", openUA)
		res, err := webCli.Do(req)
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "image/") {
			return "", fmt.Errorf("imagen: %d", res.StatusCode)
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, 20<<20))
		if err != nil {
			return "", err
		}
		part := orig + "." + newID(4)
		if err := os.WriteFile(part, b, 0o600); err != nil {
			return "", err
		}
		if err := os.Rename(part, orig); err != nil {
			return "", err
		}
	}
	// Se guarda reducida: el original puede pesar varios megas y en el móvil se notaría.
	n, _ := strconv.Atoi(size[1:])
	vf := fmt.Sprintf("scale=%d:-2", n)
	if f, err := os.Open(orig); err == nil {
		c, _, err := image.DecodeConfig(f)
		f.Close()
		if err == nil && (size[0] == 'w' && c.Width <= n || size[0] == 'h' && c.Height <= n) {
			return orig, nil
		}
	}
	if size[0] == 'h' {
		vf = fmt.Sprintf("scale=-2:%d", n)
	}
	if ffmpegBin == "" {
		return orig, nil
	}
	tmp := out + "." + newID(4) + ".jpg"
	defer os.Remove(tmp)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, ffmpegBin, "-v", "error", "-nostdin", "-y", "-i", orig, "-frames:v", "1", "-vf", vf, "-q:v", "3", tmp)
	quiet(c)
	if c.Run() != nil {
		return orig, nil
	}
	return out, os.Rename(tmp, out)
}
