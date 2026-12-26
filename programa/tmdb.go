package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	tmdbAPI = envOr("BYCINE_TMDB", "https://api.themoviedb.org/3")
	tmdbImg = envOr("BYCINE_TMDB_IMG", "https://image.tmdb.org/t/p")
	tmdbSem = make(chan struct{}, 4)
	webCli  = &http.Client{Timeout: 25 * time.Second}
)

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

var errNoKey = errors.New("falta la clave de TMDB")
var errBadKey = errors.New("TMDB no acepta esa clave")

func tmdbGet(key, path string, q url.Values, out any) error {
	if key == "" {
		return errNoKey
	}
	if q == nil {
		q = url.Values{}
	}
	if q.Get("language") == "" {
		q.Set("language", "es-ES")
	}
	bearer := len(key) > 60 // el "token de lectura" es largo; la clave clásica tiene 32 caracteres
	if !bearer {
		q.Set("api_key", key)
	}
	tmdbSem <- struct{}{}
	defer func() { <-tmdbSem }()
	for try := 0; ; try++ {
		req, _ := http.NewRequest("GET", tmdbAPI+path+"?"+q.Encode(), nil)
		req.Header.Set("Accept", "application/json")
		if bearer {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		res, err := webCli.Do(req)
		if err != nil {
			if try < 2 {
				time.Sleep(time.Second)
				continue
			}
			return errors.New("no hay conexión con TMDB")
		}
		b, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
		res.Body.Close()
		switch {
		case res.StatusCode == 200:
			return json.Unmarshal(b, out)
		case res.StatusCode == 401:
			return errBadKey
		case res.StatusCode == 429 && try < 5:
			w, _ := strconv.Atoi(res.Header.Get("Retry-After"))
			time.Sleep(time.Duration(max(w, 1)) * time.Second)
		case res.StatusCode >= 500 && try < 2:
			time.Sleep(time.Second)
		default:
			return fmt.Errorf("TMDB respondió %d", res.StatusCode)
		}
	}
}

type tmdbHit struct {
	ID       int     `json:"id"`
	Title    string  `json:"title"`
	Name     string  `json:"name"`
	OTitle   string  `json:"original_title"`
	OName    string  `json:"original_name"`
	Date     string  `json:"release_date"`
	Air      string  `json:"first_air_date"`
	Overview string  `json:"overview"`
	Poster   string  `json:"poster_path"`
	Votes    int     `json:"vote_count"`
	Pop      float64 `json:"popularity"`
	score    float64
}

func (h tmdbHit) name() string     { return h.Title + h.Name }
func (h tmdbHit) original() string { return h.OTitle + h.OName }
func (h tmdbHit) year() int        { return yearOf(h.Date + h.Air) }

func yearOf(s string) int {
	if len(s) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(s[:4])
	return y
}

func tmdbKind(kind string) string {
	if kind == "show" {
		return "tv"
	}
	return "movie"
}

func tmdbSearch(key, kind, name string, year int) ([]tmdbHit, error) {
	q := url.Values{"query": {name}, "include_adult": {"false"}}
	if year > 0 {
		if kind == "show" {
			q.Set("first_air_date_year", strconv.Itoa(year))
		} else {
			q.Set("year", strconv.Itoa(year))
		}
	}
	var r struct {
		Results []tmdbHit `json:"results"`
	}
	err := tmdbGet(key, "/search/"+tmdbKind(kind), q, &r)
	return r.Results, err
}

// tmdbMatch busca la ficha que mejor encaja con lo deducido del nombre del archivo.
func tmdbMatch(key, kind, name string, year int) (best tmdbHit, err error) {
	type try struct {
		n string
		y int
	}
	tries := []try{{name, year}}
	if year > 0 {
		tries = append(tries, try{name, 0}, try{fmt.Sprintf("%s %d", name, year), 0})
	}
	if i := strings.IndexAny(name, "-:"); i > 3 {
		tries = append(tries, try{strings.TrimSpace(name[i+1:]), year}, try{strings.TrimSpace(name[:i]), year})
	}
	for _, t := range tries {
		if t.n == "" {
			continue
		}
		hits, e := tmdbSearch(key, kind, t.n, t.y)
		if e != nil {
			return best, e
		}
		for i, h := range hits {
			if i > 9 {
				break
			}
			want := t.n
			if len(t.n) < len(name) { // búsqueda recortada: se compara también con el nombre completo
				want = name
			}
			sim := math.Max(similar(want, h.name()), similar(want, h.original()))
			s := 0.75 * sim
			switch y := h.year(); {
			case strings.HasSuffix(t.n, strconv.Itoa(year)) && t.y == 0 && year > 0 && t.n != name:
				s += 0.08 // el "año" era parte del título
			case year == 0:
				s += 0.12
			case y == year:
				s += 0.25
			case y == year-1 || y == year+1:
				s += 0.15
			default:
				s -= 0.2
			}
			s += math.Min(0.05, math.Log10(float64(h.Votes)+1)/90) - float64(i)*0.004
			h.score = s
			if s > best.score {
				best = h
			}
		}
		if best.score >= 0.9 {
			break
		}
	}
	return best, nil
}

type tmdbPerson struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Character string `json:"character"`
	Job       string `json:"job"`
	Dept      string `json:"department"`
	Photo     string `json:"profile_path"`
	Roles     []struct {
		Character string `json:"character"`
	} `json:"roles"`
	Jobs []struct {
		Job string `json:"job"`
	} `json:"jobs"`
}

type tmdbDetail struct {
	ID       int     `json:"id"`
	Title    string  `json:"title"`
	Name     string  `json:"name"`
	OTitle   string  `json:"original_title"`
	OName    string  `json:"original_name"`
	Date     string  `json:"release_date"`
	Air      string  `json:"first_air_date"`
	Overview string  `json:"overview"`
	Tagline  string  `json:"tagline"`
	Poster   string  `json:"poster_path"`
	Backdrop string  `json:"backdrop_path"`
	Runtime  int     `json:"runtime"`
	EpRun    []int   `json:"episode_run_time"`
	Vote     float64 `json:"vote_average"`
	Genres   []struct {
		Name string `json:"name"`
	} `json:"genres"`
	Countries []struct {
		Name string `json:"name"`
		Code string `json:"iso_3166_1"`
	} `json:"production_countries"`
	CreatedBy []tmdbPerson `json:"created_by"`
	Seasons   []struct {
		N        int    `json:"season_number"`
		Name     string `json:"name"`
		Overview string `json:"overview"`
		Poster   string `json:"poster_path"`
	} `json:"seasons"`
	Credits struct {
		Cast []tmdbPerson `json:"cast"`
		Crew []tmdbPerson `json:"crew"`
	} `json:"credits"`
	Aggregate struct {
		Cast []tmdbPerson `json:"cast"`
		Crew []tmdbPerson `json:"crew"`
	} `json:"aggregate_credits"`
	Releases struct {
		Results []struct {
			C    string `json:"iso_3166_1"`
			List []struct {
				Cert string `json:"certification"`
			} `json:"release_dates"`
		} `json:"results"`
	} `json:"release_dates"`
	Ratings struct {
		Results []struct {
			C      string `json:"iso_3166_1"`
			Rating string `json:"rating"`
		} `json:"results"`
	} `json:"content_ratings"`
}

var genreES = map[string][]string{"Action & Adventure": {"Acción", "Aventura"}, "Sci-Fi & Fantasy": {"Ciencia ficción", "Fantasía"}, "War & Politics": {"Bélica"},
	"Kids": {"Infantil"}, "Soap": {"Telenovela"}, "Talk": {"Programa"}, "Reality": {"Telerrealidad"}, "News": {"Noticias"}, "Película de TV": {"Película de TV"}, "Suspense": {"Suspense"}}

var reNum = regexp.MustCompile(`\d+`)

func ageOf(country, cert string) (int, bool) {
	c := strings.ToUpper(strings.TrimSpace(cert))
	if c == "" {
		return 0, false
	}
	if country == "US" {
		v, ok := map[string]int{"G": 0, "PG": 7, "PG-13": 12, "R": 16, "NC-17": 18, "TV-Y": 0, "TV-G": 0, "TV-Y7": 7, "TV-PG": 7, "TV-14": 12, "TV-MA": 18}[c]
		return v, ok
	}
	if n := reNum.FindString(c); n != "" {
		v, _ := strconv.Atoi(n)
		return v, v <= 18
	}
	switch c {
	case "A", "APTA", "TP", "AI", "AL":
		return 0, true
	case "X":
		return 18, true
	}
	return 0, false
}

func pid(id int) string { return strconv.Itoa(id) }

// applyTMDB rellena el título con la ficha completa. Se llama sin cerrojo.
func applyTMDB(key string, t *Title, id int) error {
	var d tmdbDetail
	kind := tmdbKind(t.Kind)
	extra := "credits,release_dates"
	if kind == "tv" {
		extra = "aggregate_credits,content_ratings"
	}
	path := fmt.Sprintf("/%s/%d", kind, id)
	if err := tmdbGet(key, path, url.Values{"append_to_response": {extra}}, &d); err != nil {
		return err
	}
	if d.Overview == "" {
		var en tmdbDetail
		if tmdbGet(key, path, url.Values{"language": {"en-US"}}, &en) == nil {
			d.Overview = en.Overview
		}
	}
	t.Wiki, t.Maze = "", 0
	t.TMDB, t.Name, t.Original, t.Year = d.ID, d.Title+d.Name, d.OTitle+d.OName, yearOf(d.Date+d.Air)
	if t.Original == t.Name {
		t.Original = ""
	}
	t.Overview, t.Tagline, t.Rating = d.Overview, d.Tagline, math.Round(d.Vote*10)/10
	if !strings.HasPrefix(t.Poster, "u-") {
		t.Poster = imgName(d.Poster)
	}
	t.Backdrop = imgName(d.Backdrop)
	t.Runtime = d.Runtime
	if t.Runtime == 0 && len(d.EpRun) > 0 {
		t.Runtime = d.EpRun[0]
	}
	t.Genres = nil
	seen := map[string]bool{}
	for _, g := range d.Genres {
		names := genreES[g.Name]
		if names == nil {
			names = []string{g.Name}
		}
		for _, n := range names {
			if !seen[n] {
				seen[n] = true
				t.Genres = append(t.Genres, n)
			}
		}
	}
	t.Country = nil
	for _, c := range d.Countries {
		t.Country = append(t.Country, c.Name)
	}
	t.Age = -1
	certs := map[string]string{}
	for _, r := range d.Releases.Results {
		for _, x := range r.List {
			if x.Cert != "" && certs[r.C] == "" {
				certs[r.C] = x.Cert
			}
		}
	}
	for _, r := range d.Ratings.Results {
		certs[r.C] = r.Rating
	}
	for _, c := range []string{"ES", "DE", "US", "FR", "NL"} {
		if v, ok := ageOf(c, certs[c]); ok {
			t.Age = v
			break
		}
	}
	t.Cast, t.Crew = nil, nil
	cast, crew := d.Credits.Cast, d.Credits.Crew
	if kind == "tv" {
		cast, crew = d.Aggregate.Cast, d.Aggregate.Crew
	}
	for i, p := range cast {
		if i >= 40 {
			break
		}
		role := p.Character
		if role == "" && len(p.Roles) > 0 {
			role = p.Roles[0].Character
		}
		t.Cast = append(t.Cast, Credit{pid(p.ID), p.Name, role, imgName(p.Photo), ""})
	}
	add := func(p tmdbPerson, job string) {
		for i, c := range t.Crew {
			if c.ID == pid(p.ID) {
				if !strings.Contains(c.Role, job) {
					t.Crew[i].Role += ", " + strings.ToLower(job)
				}
				return
			}
		}
		if len(t.Crew) < 16 {
			t.Crew = append(t.Crew, Credit{pid(p.ID), p.Name, job, imgName(p.Photo), ""})
		}
	}
	for _, p := range d.CreatedBy {
		add(p, "Creación")
	}
	jobs := []struct{ en, es string }{{"Director", "Dirección"}, {"Screenplay", "Guion"}, {"Writer", "Guion"}, {"Story", "Historia"}, {"Novel", "Novela original"}, {"Original Music Composer", "Música"}, {"Director of Photography", "Fotografía"}}
	for _, j := range jobs {
		for _, p := range crew {
			ok := p.Job == j.en
			for _, x := range p.Jobs {
				ok = ok || x.Job == j.en
			}
			if ok && !(kind == "tv" && j.en == "Director" && len(t.Crew) > 5) {
				add(p, j.es)
			}
		}
	}
	if kind == "tv" {
		t.Seasons = map[string]*Season{}
		for _, s := range d.Seasons {
			t.Seasons[strconv.Itoa(s.N)] = &Season{s.Name, s.Overview, imgName(s.Poster)}
		}
	}
	return nil
}

type tmdbEpisode struct {
	N        int    `json:"episode_number"`
	Name     string `json:"name"`
	Overview string `json:"overview"`
	Still    string `json:"still_path"`
}

func tmdbSeason(key string, id, n int) (map[int]tmdbEpisode, error) {
	var r struct {
		Episodes []tmdbEpisode `json:"episodes"`
	}
	if err := tmdbGet(key, fmt.Sprintf("/tv/%d/season/%d", id, n), nil, &r); err != nil {
		return nil, err
	}
	m := map[int]tmdbEpisode{}
	for _, e := range r.Episodes {
		m[e.N] = e
	}
	return m, nil
}

// fetchPerson trae la biografía y la filmografía completa.
func fetchPerson(key, id string) (*Person, error) {
	var d struct {
		Name     string `json:"name"`
		Bio      string `json:"biography"`
		Birthday string `json:"birthday"`
		Deathday string `json:"deathday"`
		Place    string `json:"place_of_birth"`
		Photo    string `json:"profile_path"`
		Combined struct {
			Cast []struct {
				tmdbHit
				Media string `json:"media_type"`
				Char  string `json:"character"`
				Gen   []int  `json:"genre_ids"`
			} `json:"cast"`
			Crew []struct {
				tmdbHit
				Media string `json:"media_type"`
				Job   string `json:"job"`
			} `json:"crew"`
		} `json:"combined_credits"`
	}
	if _, err := strconv.Atoi(id); err != nil {
		return nil, errors.New("persona sin ficha en TMDB")
	}
	if err := tmdbGet(key, "/person/"+id, url.Values{"append_to_response": {"combined_credits"}}, &d); err != nil {
		return nil, err
	}
	if d.Bio == "" {
		var en struct {
			Bio string `json:"biography"`
		}
		if tmdbGet(key, "/person/"+id, url.Values{"language": {"en-US"}}, &en) == nil {
			d.Bio = en.Bio
		}
	}
	p := &Person{ID: id, Name: d.Name, Photo: imgName(d.Photo), Bio: d.Bio, Birthday: d.Birthday, Deathday: d.Deathday, Place: d.Place, Fetched: time.Now()}
	seen := map[string]bool{}
	put := func(h tmdbHit, media, role string) {
		k := fmt.Sprint(media, h.ID)
		if seen[k] || h.name() == "" {
			return
		}
		seen[k] = true
		kind := "movie"
		if media == "tv" {
			kind = "show"
		}
		p.Films = append(p.Films, Film{h.ID, kind, h.name(), h.year(), role, imgName(h.Poster), h.Votes})
	}
	for _, c := range d.Combined.Cast {
		talk := false
		for _, g := range c.Gen {
			talk = talk || g == 10767 || g == 10763 // entrevistas y noticias
		}
		if !talk {
			put(c.tmdbHit, c.Media, c.Char)
		}
	}
	for _, c := range d.Combined.Crew {
		if c.Job == "Director" {
			put(c.tmdbHit, c.Media, "Dirección")
		}
	}
	sort.SliceStable(p.Films, func(i, j int) bool { return p.Films[i].Year > p.Films[j].Year })
	return p, nil
}

// ---------- Imágenes ----------

func imgName(p string) string { return strings.TrimPrefix(p, "/") }

var reImg = regexp.MustCompile(`^[A-Za-z0-9_-]+\.(?:jpg|png|webp)$`)
var imgSizes = map[string]bool{"w185": true, "w342": true, "w500": true, "w780": true, "w1280": true, "h632": true}

func tmdbImage(size, name string) (string, error) {
	if !imgSizes[size] || !reImg.MatchString(name) {
		return "", errors.New("imagen no válida")
	}
	db.RLock()
	ext := db.Imgs[name]
	db.RUnlock()
	if ext != "" {
		return extImage(size, name, ext)
	}
	out := filepath.Join(db.dir, "imagenes", size+"-"+name)
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", tmdbImg+"/"+size+"/"+name, nil)
	res, err := webCli.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("imagen: %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 12<<20))
	if err != nil {
		return "", err
	}
	tmp := out + "." + newID(4)
	if err = os.WriteFile(tmp, b, 0o600); err != nil {
		return "", err
	}
	return out, os.Rename(tmp, out)
}
