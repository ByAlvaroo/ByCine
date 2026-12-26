package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var videoExt = map[string]bool{".mkv": true, ".mp4": true, ".m4v": true, ".avi": true, ".mov": true, ".webm": true, ".wmv": true, ".flv": true, ".mpg": true, ".mpeg": true,
	".ts": true, ".m2ts": true, ".mts": true, ".divx": true, ".ogv": true, ".3gp": true, ".vob": true}

type ScanState struct {
	Running bool      `json:"running"`
	Step    string    `json:"step"`
	Done    int       `json:"done"`
	Total   int       `json:"total"`
	Now     string    `json:"now"`
	Last    time.Time `json:"last"`
	Added   int       `json:"added"`
	Removed int       `json:"removed"`
	Error   string    `json:"error"`
	Offline []string  `json:"offline"` // carpetas que no están disponibles
}

var scan struct {
	sync.Mutex
	ScanState
	again bool
	gone  map[string]bool
}

func scanStatus() ScanState {
	scan.Lock()
	defer scan.Unlock()
	s := scan.ScanState
	s.Offline = append([]string{}, s.Offline...)
	return s
}

func setStep(step string, total int) {
	scan.Lock()
	scan.Step, scan.Done, scan.Total, scan.Now = step, 0, total, ""
	scan.Unlock()
}

func tick(now string) {
	scan.Lock()
	scan.Done++
	scan.Now = now
	scan.Unlock()
}

func startScan() {
	scan.Lock()
	defer scan.Unlock()
	if scan.Running {
		scan.again = true
		return
	}
	scan.ScanState = ScanState{Running: true, Step: "Buscando vídeos"}
	go func() {
		for {
			err := runScan()
			scan.Lock()
			scan.Error = ""
			if err != nil {
				scan.Error = err.Error()
			}
			if !scan.again {
				scan.Running, scan.Step, scan.Now, scan.Last = false, "", "", time.Now()
				scan.Unlock()
				db.flush()
				return
			}
			scan.again = false
			scan.Unlock()
		}
	}()
}

type found struct {
	path, rel string
	folder    Folder
	size      int64
	mtime     int64
	base      string // nombre de la carpeta importada
	remote    *File  // ya analizado, si viene de otro ordenador
}

func skipDir(n string) bool {
	return strings.HasPrefix(n, ".") || strings.HasPrefix(n, "$") || strings.EqualFold(n, "System Volume Information") || strings.EqualFold(n, "@eaDir")
}

func runScan() error {
	setStep("Buscando vídeos", 0)
	fixVolumes()
	fromNodes := syncNodes()
	db.RLock()
	folders := make([]Folder, 0)
	for _, f := range db.Config.Folders {
		folders = append(folders, *f)
	}
	db.RUnlock()

	files := map[string]found{}
	online := map[string]bool{}
	var offline []string
	for _, fo := range folders {
		if fo.Node != "" {
			l, ok := fromNodes[fo.ID]
			if !ok {
				offline = append(offline, fo.ID)
				continue
			}
			online[fo.ID] = true
			for _, x := range l {
				x.folder = fo
				files[x.path] = x
				tick(filepath.Base(x.rel))
			}
			continue
		}
		if !folderHere(fo) {
			offline = append(offline, fo.ID)
			continue
		}
		broken := false
		filepath.WalkDir(fo.Path, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				broken = true
				return nil
			}
			if d.IsDir() {
				if p != fo.Path && skipDir(d.Name()) {
					return fs.SkipDir
				}
				return nil
			}
			ext := strings.ToLower(filepath.Ext(p))
			if !videoExt[ext] || strings.HasPrefix(d.Name(), ".") {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			low := strings.ToLower(strings.TrimSuffix(d.Name(), filepath.Ext(p)))
			if info.Size() < 300<<20 && (low == "sample" || low == "trailer" || strings.HasSuffix(low, "-sample") || strings.HasSuffix(low, "-trailer") || strings.HasSuffix(low, ".sample")) {
				return nil
			}
			rel, _ := filepath.Rel(fo.Path, p)
			if _, dup := files[p]; !dup {
				files[p] = found{path: p, rel: rel, folder: fo, size: info.Size(), mtime: info.ModTime().Unix(), base: filepath.Base(fo.Path)}
				tick(d.Name())
			}
			return nil
		})
		online[fo.ID] = !broken
	}
	scan.Lock()
	scan.Offline = offline
	scan.Unlock()

	// Qué hay nuevo, qué ha cambiado y qué ha desaparecido.
	db.Lock()
	byPath := map[string]*File{}
	valid := map[string]bool{}
	for _, fo := range folders {
		valid[fo.ID] = true
	}
	var gone []*File
	for id, f := range db.Files {
		if !valid[f.FolderID] {
			delete(db.Files, id)
			continue
		}
		byPath[f.Path] = f
		if x, ok := files[f.Path]; ok {
			f.Missing = x.remote != nil && x.remote.Missing
		} else if online[f.FolderID] {
			gone = append(gone, f)
		} else {
			f.Missing = true
		}
	}
	var todo []found
	for p, x := range files {
		f := byPath[p]
		if x.remote != nil {
			if f == nil || f.Size != x.size || f.MTime != x.mtime || f.Bad != x.remote.Bad || f.FolderID != x.folder.ID || f.Show != x.remote.Show || len(f.Subs) != len(x.remote.Subs) {
				todo = append(todo, x)
			}
			continue
		}
		if f == nil || f.Size != x.size || f.MTime != x.mtime || f.Bad != "" {
			todo = append(todo, x)
		}
	}
	removed := 0
	for _, g := range gone { // ¿solo ha cambiado de sitio o de nombre?
		moved := false
		for i, x := range todo {
			if x.remote == nil && g.Node == "" && x.size == g.Size && x.mtime == g.MTime && byPath[x.path] == nil {
				g.Path, g.FolderID, g.Missing = x.path, x.folder.ID, false
				placeFile(g, x)
				todo = append(todo[:i], todo[i+1:]...)
				moved = true
				break
			}
		}
		if !moved {
			delete(db.Files, g.ID)
			removed++
		}
	}
	db.touchLib()
	db.Unlock()
	scan.Lock()
	scan.Removed = removed
	scan.Unlock()

	sort.Slice(todo, func(i, j int) bool { return todo[i].path < todo[j].path })
	setStep("Analizando vídeos", len(todo))
	var wg sync.WaitGroup
	ch := make(chan found)
	for range min(4, max(2, runtime.NumCPU()/2)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for x := range ch {
				f := &File{ID: newID(8), Added: time.Now()}
				db.RLock()
				if old := byPath[x.path]; old != nil {
					f.ID, f.Added, f.TitleID = old.ID, old.Added, old.TitleID
				}
				db.RUnlock()
				if x.remote != nil {
					cp := *x.remote
					cp.ID, cp.Added, cp.TitleID = f.ID, f.Added, f.TitleID
					f = &cp
				}
				f.Path, f.FolderID, f.Size, f.MTime = x.path, x.folder.ID, x.size, x.mtime
				if x.remote == nil {
					if err := probe(f); err != nil {
						f.Bad = err.Error()
					}
				}
				db.Lock()
				if byPath[x.path] == nil {
					scan.Lock()
					scan.Added++
					scan.Unlock()
				}
				db.Files[f.ID] = f
				placeFile(f, x)
				db.touchLib()
				db.Unlock()
				tick(filepath.Base(x.rel))
			}
		}()
	}
	for _, x := range todo {
		ch <- x
	}
	close(ch)
	wg.Wait()

	pruneTitles()
	numberLoose()
	err := fetchCards(false)
	pruneTitles()

	// Índice de cortes de los archivos que se podrán emitir sin recodificar.
	db.RLock()
	var need []File
	for _, f := range db.Files {
		if needKeys(f) {
			need = append(need, *f)
		}
	}
	db.RUnlock()
	setStep("Preparando la reproducción", len(need))
	for _, f := range need {
		tick(filepath.Base(f.Path))
		k, e := findKeys(&f)
		if e != nil {
			log.Println("índice de", f.Path, e)
		}
		var cuts []float64
		if c := cutPoints(k, f.Duration); len(k) > 1 && longestGap(c, f.Duration) <= 25 {
			cuts = c
		}
		db.Lock()
		if g := db.Files[f.ID]; g != nil && g.MTime == f.MTime {
			g.Keys, g.KeysDone = cuts, true
			db.touchLib()
		}
		db.Unlock()
	}
	return err
}

func titleKey(g Guess) string { return g.Kind + "|" + norm(g.Name) + "|" + strconv.Itoa(yearKey(g)) }

func yearKey(g Guess) int {
	if g.Kind == "show" { // una serie es la misma aunque unos archivos lleven el año y otros no
		return 0
	}
	return g.Year
}

// placeFile asigna el archivo a su título. Con el cerrojo de escritura cogido.
func placeFile(f *File, x found) {
	g := guess(x.rel, x.base, x.folder.Kind)
	if g.Name == "" {
		g.Name = strings.TrimSuffix(filepath.Base(x.rel), filepath.Ext(x.rel))
	}
	key := titleKey(g)
	if g.Kind == "video" { // cada vídeo suelto es su propio título
		key = "video|" + f.ID
	}
	f.Season, f.Episode, f.EpEnd = g.Season, g.Episode, g.EpEnd
	if f.EpName == "" {
		f.EpName = g.EpName
	}
	if cur := db.Titles[f.TitleID]; cur != nil && cur.Status == "manual" {
		return // colocado a mano: se respeta
	}
	for _, t := range db.Titles {
		for _, k := range t.Keys {
			if k == key {
				f.TitleID = t.ID
				return
			}
		}
	}
	t := &Title{ID: newID(6), Keys: []string{key}, Kind: g.Kind, Name: g.Name, Year: g.Year, Age: -1, Added: f.Added, Status: "none", GuessN: g.Name, GuessY: g.Year}
	if g.Kind == "video" {
		t.Status = "ok"
		if g.Group != "" {
			t.Genres = []string{g.Group}
		}
		t.Added = time.Unix(f.MTime, 0)
	}
	db.Titles[t.ID] = t
	f.TitleID = t.ID
}

// numberLoose numera los capítulos de los que no se sabe el número, por orden de nombre.
func numberLoose() {
	db.Lock()
	defer db.Unlock()
	loose := map[string][]*File{}
	top := map[string]int{}
	for _, f := range db.Files {
		if t := db.Titles[f.TitleID]; t != nil && t.Kind == "show" {
			k := fmt.Sprint(f.TitleID, "|", f.Season)
			if f.Episode == 0 {
				loose[k] = append(loose[k], f)
			}
			top[k] = max(top[k], f.Episode, f.EpEnd)
		}
	}
	for k, l := range loose {
		sort.Slice(l, func(i, j int) bool { return norm(l[i].shown()) < norm(l[j].shown()) })
		for i, f := range l {
			f.Episode = top[k] + i + 1
		}
	}
	if len(loose) > 0 {
		db.touchLib()
	}
}

func pruneTitles() {
	db.Lock()
	defer db.Unlock()
	used := map[string]bool{}
	for _, f := range db.Files {
		used[f.TitleID] = true
	}
	for id := range db.Titles {
		if !used[id] {
			delete(db.Titles, id)
			db.touchLib()
		}
	}
}

// fetchCards busca en TMDB las fichas que faltan. Con all, también reintenta las que no se encontraron.
func fetchCards(all bool) error {
	db.RLock()
	key := db.Config.TMDBKey
	var todo []Title
	for _, t := range db.Titles {
		if t.Kind != "video" && t.TMDB == 0 && !t.Locked && t.Status != "manual" && (all || !t.Tried) && (key != "" || t.Wiki == "") {
			todo = append(todo, *t)
		}
	}
	db.RUnlock()
	setStep("Buscando las fichas", len(todo))
	sort.Slice(todo, func(i, j int) bool { return todo[i].Name < todo[j].Name })
	var wg sync.WaitGroup
	var mu sync.Mutex
	var first error
	downs := 0
	fail := func(err error) {
		mu.Lock()
		if errors.Is(err, errNoNet) {
			downs++
		}
		if first == nil && err != nil {
			first = err
		}
		mu.Unlock()
	}
	ch := make(chan Title)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range ch {
				mu.Lock()
				k := key
				if errors.Is(first, errBadKey) {
					k = ""
				}
				down := downs >= 3
				mu.Unlock()
				if down { // no hay internet: no se insiste título por título
					continue
				}
				done, err := findCard(k, &t)
				if errors.Is(err, errBadKey) { // la clave no vale: se avisa y se sigue con las bases abiertas
					fail(err)
					done, err = findCard("", &t)
				}
				fail(err)
				if done || err == nil {
					t.Tried = true
					fetchEpisodes(k, saveTitle(t))
				}
				tick(t.Name)
			}
		}()
	}
	for _, t := range todo {
		ch <- t
	}
	close(ch)
	wg.Wait()

	if downs > 0 {
		time.AfterFunc(10*time.Minute, startScan)
	}

	// Capítulos nuevos de series que ya tenían ficha.
	db.RLock()
	shows := map[string]bool{}
	for _, f := range db.Files {
		if t := db.Titles[f.TitleID]; t != nil && t.Kind == "show" && (t.TMDB > 0 && key != "" || t.Maze > 0) && f.Still == "" && f.EpText == "" && time.Since(f.Added) < 72*time.Hour {
			shows[t.ID] = true
		}
	}
	db.RUnlock()
	for id := range shows {
		fetchEpisodes(key, id)
	}
	return first
}

// findCard busca la ficha: con clave, en TMDB; sin ella, o si TMDB no la tiene, en las bases abiertas.
func findCard(key string, t *Title) (bool, error) {
	put := func(score float64) {
		t.Status = "ok"
		if score < 0.8 {
			t.Status = "review"
		}
	}
	if key != "" {
		if t.Hint > 0 && t.Status == "ok" && applyTMDB(key, t, t.Hint) == nil {
			return true, nil
		}
		h, err := tmdbMatch(key, t.Kind, t.GuessN, t.GuessY)
		if err != nil {
			return false, err
		}
		if h.score >= 0.5 {
			if err := applyTMDB(key, t, h.ID); err != nil {
				return false, err
			}
			put(h.score)
			return true, nil
		}
	}
	if t.Wiki != "" {
		return true, nil
	}
	h, err := openMatch(t.Kind, t.GuessN, t.GuessY)
	if err != nil {
		return false, err
	}
	if h.score < 0.5 {
		return false, nil
	}
	if err := applyOpen(t, h); err != nil {
		return false, err
	}
	put(h.score)
	return true, nil
}

// saveTitle guarda la ficha y junta los títulos repetidos.
func saveTitle(t Title) string {
	db.Lock()
	defer db.Unlock()
	cur := db.Titles[t.ID]
	if cur == nil {
		return ""
	}
	t.Keys = cur.Keys
	*cur = t
	if t.TMDB > 0 || t.Wiki != "" {
		for id, o := range db.Titles {
			if id != t.ID && o.TMDB == t.TMDB && o.Wiki == t.Wiki && o.Kind == t.Kind {
				for _, f := range db.Files {
					if f.TitleID == t.ID {
						f.TitleID = id
					}
				}
				o.Keys = append(o.Keys, t.Keys...)
				delete(db.Titles, t.ID)
				db.touchLib()
				return id
			}
		}
	}
	db.touchLib()
	return t.ID
}

func fetchEpisodes(key, titleID string) {
	db.RLock()
	t := db.Titles[titleID]
	seasons := map[int]bool{}
	id, maze := 0, 0
	if t != nil && t.Kind == "show" && t.TMDB == 0 {
		maze = t.Maze
	}
	if t != nil && t.Kind == "show" && t.TMDB > 0 && key != "" {
		id = t.TMDB
		for _, f := range db.Files {
			if f.TitleID == titleID {
				seasons[f.Season] = true
			}
		}
	}
	db.RUnlock()
	if maze > 0 {
		openEpisodes(titleID, maze)
	}
	for n := range seasons {
		eps, err := tmdbSeason(key, id, n)
		if err != nil {
			continue
		}
		db.Lock()
		for _, f := range db.Files {
			if f.TitleID == titleID && f.Season == n {
				if e, ok := eps[f.Episode]; ok {
					f.EpName, f.EpText, f.Still = e.Name, e.Overview, imgName(e.Still)
				}
			}
		}
		db.touchLib()
		db.Unlock()
	}
}

func scanLoop() {
	for {
		db.RLock()
		n := len(db.Config.Folders) + len(db.Config.Nodes)
		db.RUnlock()
		if n > 0 {
			startScan()
		}
		time.Sleep(6 * time.Hour)
	}
}
