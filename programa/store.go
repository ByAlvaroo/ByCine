package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ---------- Tipos guardados en disco ----------

type Config struct {
	Name          string    `json:"name"`
	TMDBKey       string    `json:"tmdbKey"`
	RemoteQuality int       `json:"remoteQuality"` // calidad de partida fuera de casa (altura); 0 = original
	RemoteURL     string    `json:"remoteUrl"`
	Folders       []*Folder `json:"folders"`
	NextDevice    int       `json:"nextDevice"`
	Install       string    `json:"install"`             // identifica esta instalación
	Nodes         []*Node   `json:"nodes,omitempty"`     // otros ordenadores vinculados
	ShareCode     string    `json:"shareCode,omitempty"` // vacío = este ordenador no comparte con otros
}

// Node es otro ordenador con ByCine cuyos vídeos se suman a esta videoteca.
type Node struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
	Code string `json:"code"`
}

type Folder struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Name string `json:"name"`
	Kind string `json:"kind"`           // auto | movies | shows | other
	Vol  string `json:"vol,omitempty"`  // número de serie del disco, por si cambia de letra
	Node string `json:"node,omitempty"` // vacío = carpeta de este ordenador
}

type Limits struct {
	MaxDevices int      `json:"maxDevices"` // 0 = sin límite
	MaxScreens int      `json:"maxScreens"` // 0 = sin límite
	Approve    bool     `json:"approve"`
	Folders    []string `json:"folders"` // vacío = todas
	MaxAge     int      `json:"maxAge"`  // 0 = sin límite
	MaxQuality int      `json:"maxQuality"`
	Until      string   `json:"until"` // AAAA-MM-DD, vacío = no caduca
}

type User struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Salt      string    `json:"salt"`
	Hash      string    `json:"hash"`
	Admin     bool      `json:"admin"`
	Owner     bool      `json:"owner"` // la primera cuenta: nadie más puede borrarla ni cambiarla
	Paused    bool      `json:"paused"`
	Limits    Limits    `json:"limits"`
	Created   time.Time `json:"created"`
	AudioPref string    `json:"audioPref"`
	SubPref   string    `json:"subPref"`
}

type Device struct {
	ID       string    `json:"id"`
	Num      int       `json:"num"`
	UserID   string    `json:"userId"`
	Browser  string    `json:"browser"` // identificador guardado en la cookie del navegador
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Model    string    `json:"model"`
	OS       string    `json:"os"`
	App      string    `json:"app"`
	Screen   string    `json:"screen"`
	IP       string    `json:"ip"`
	Remote   bool      `json:"remote"`
	First    time.Time `json:"first"`
	Last     time.Time `json:"last"`
	Approved bool      `json:"approved"`
	Blocked  bool      `json:"blocked"`
}

type Session struct {
	Token    string    `json:"token"` // sha256 del token
	UserID   string    `json:"userId"`
	DeviceID string    `json:"deviceId"`
	Created  time.Time `json:"created"`
	Last     time.Time `json:"last"`
}

type Credit struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Role  string `json:"role,omitempty"`
	Photo string `json:"photo,omitempty"`
	Q     string `json:"q,omitempty"` // en Wikidata, si la ficha viene de ahí
}

type Season struct {
	Name     string `json:"name"`
	Overview string `json:"overview,omitempty"`
	Poster   string `json:"poster,omitempty"`
}

type Title struct {
	ID       string             `json:"id"`
	Keys     []string           `json:"keys"`
	Kind     string             `json:"kind"` // movie | show | video
	Name     string             `json:"name"`
	Original string             `json:"original,omitempty"`
	Year     int                `json:"year,omitempty"`
	Overview string             `json:"overview,omitempty"`
	Tagline  string             `json:"tagline,omitempty"`
	Genres   []string           `json:"genres,omitempty"`
	Runtime  int                `json:"runtime,omitempty"`
	Rating   float64            `json:"rating,omitempty"`
	Age      int                `json:"age"` // -1 = sin calificar
	Poster   string             `json:"poster,omitempty"`
	Backdrop string             `json:"backdrop,omitempty"`
	TMDB     int                `json:"tmdb,omitempty"`
	Wiki     string             `json:"wiki,omitempty"` // ficha de las bases abiertas: Q de Wikidata o m de TVmaze
	Maze     int                `json:"maze,omitempty"`
	Hint     int                `json:"hint,omitempty"` // su número en TMDB, por si luego se pone la clave
	Cast     []Credit           `json:"cast,omitempty"`
	Crew     []Credit           `json:"crew,omitempty"`
	Country  []string           `json:"country,omitempty"`
	Seasons  map[string]*Season `json:"seasons,omitempty"`
	Added    time.Time          `json:"added"`
	Status   string             `json:"status"` // ok | review | none | manual
	Locked   bool               `json:"locked"`
	GuessN   string             `json:"guessName"`
	GuessY   int                `json:"guessYear"`
	Tried    bool               `json:"tried"`
}

type Video struct {
	Index  int     `json:"index"`
	Codec  string  `json:"codec"`
	Tag    string  `json:"tag"`
	Pix    string  `json:"pix"`
	W      int     `json:"w"`
	H      int     `json:"h"`
	FPS    float64 `json:"fps"`
	HDR    bool    `json:"hdr"`
	Inter  bool    `json:"inter"`
	Level  int     `json:"level"`
	Trans  string  `json:"trans"`
	Prim   string  `json:"prim"`
	Matrix string  `json:"matrix"`
}

type Audio struct {
	Index   int    `json:"index"`
	Codec   string `json:"codec"`
	Ch      int    `json:"ch"`
	Lang    string `json:"lang"`
	Title   string `json:"title,omitempty"`
	Default bool   `json:"default,omitempty"`
}

type Sub struct {
	Index  int    `json:"index"` // -1 si es un archivo aparte
	Path   string `json:"path,omitempty"`
	Codec  string `json:"codec"`
	Lang   string `json:"lang"`
	Title  string `json:"title,omitempty"`
	Forced bool   `json:"forced,omitempty"`
}

type File struct {
	ID       string    `json:"id"`
	Path     string    `json:"path"`
	FolderID string    `json:"folderId"`
	TitleID  string    `json:"titleId"`
	Season   int       `json:"season"`
	Episode  int       `json:"episode"`
	EpEnd    int       `json:"epEnd,omitempty"`
	EpName   string    `json:"epName,omitempty"`
	EpText   string    `json:"epText,omitempty"`
	Still    string    `json:"still,omitempty"`
	Size     int64     `json:"size"`
	MTime    int64     `json:"mtime"`
	Duration float64   `json:"duration"`
	Format   string    `json:"format"`
	Bitrate  int64     `json:"bitrate"`
	Video    *Video    `json:"video"`
	Audio    []Audio   `json:"audio"`
	Subs     []Sub     `json:"subs"`
	Keys     []float64 `json:"keys,omitempty"` // instantes de corte para emitir sin recodificar
	KeysDone bool      `json:"keysDone,omitempty"`
	Added    time.Time `json:"added"`
	Bad      string    `json:"bad,omitempty"`
	Missing  bool      `json:"missing,omitempty"`
	Node     string    `json:"node,omitempty"`     // ordenador donde está; vacío = este
	RemoteID string    `json:"remoteId,omitempty"` // su identificador en ese ordenador
	Show     string    `json:"show,omitempty"`     // ruta para enseñar, si está en otro ordenador
}

type Person struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Photo    string    `json:"photo,omitempty"`
	Bio      string    `json:"bio,omitempty"`
	Birthday string    `json:"birthday,omitempty"`
	Deathday string    `json:"deathday,omitempty"`
	Place    string    `json:"place,omitempty"`
	Films    []Film    `json:"films,omitempty"`
	Fetched  time.Time `json:"fetched"`
}

type Film struct {
	TMDB   int    `json:"tmdb"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Year   int    `json:"year"`
	Role   string `json:"role,omitempty"`
	Poster string `json:"poster,omitempty"`
	Votes  int    `json:"votes"`
}

type Progress struct {
	Pos  float64   `json:"pos"`
	Dur  float64   `json:"dur"`
	Done bool      `json:"done"`
	At   time.Time `json:"at"`
}

type Event struct {
	At     time.Time `json:"at"`
	User   string    `json:"user"`
	Device string    `json:"device"`
	What   string    `json:"what"`
	IP     string    `json:"ip"`
}

// ---------- Almacén ----------

type mainData struct {
	Config   Config              `json:"config"`
	Users    map[string]*User    `json:"users"`
	Devices  map[string]*Device  `json:"devices"`
	Sessions map[string]*Session `json:"sessions"`
	Events   []Event             `json:"events"`
	Invites  map[string]*Invite  `json:"invites,omitempty"`
}

type libData struct {
	Titles map[string]*Title  `json:"titles"`
	Files  map[string]*File   `json:"files"`
	People map[string]*Person `json:"people"`
	Imgs   map[string]string  `json:"imgs,omitempty"` // de dónde sale cada imagen que no es de TMDB
}

type useData struct {
	Progress map[string]map[string]*Progress `json:"progress"` // usuario -> archivo
	List     map[string][]string             `json:"list"`     // usuario -> títulos
}

type Store struct {
	sync.RWMutex
	dir string
	mainData
	libData
	useData
	dirty  [3]bool
	libVer int64 // cambia con cada modificación de la biblioteca
	saveMu sync.Mutex
}

var db *Store

func openStore(dir string) (*Store, error) {
	for _, d := range []string{dir, filepath.Join(dir, "imagenes"), filepath.Join(dir, "subtitulos")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	s := &Store{dir: dir, libVer: time.Now().UnixNano()}
	for name, v := range map[string]any{"datos.json": &s.mainData, "biblioteca.json": &s.libData, "progreso.json": &s.useData} {
		if err := loadJSON(filepath.Join(dir, name), v); err != nil {
			return nil, err
		}
	}
	if s.Users == nil {
		s.Users = map[string]*User{}
	}
	if s.Invites == nil {
		s.Invites = map[string]*Invite{}
	}
	if s.Devices == nil {
		s.Devices = map[string]*Device{}
	}
	if s.Sessions == nil {
		s.Sessions = map[string]*Session{}
	}
	if s.Titles == nil {
		s.Titles = map[string]*Title{}
	}
	if s.Imgs == nil {
		s.Imgs = map[string]string{}
	}
	if s.Files == nil {
		s.Files = map[string]*File{}
	}
	if s.People == nil {
		s.People = map[string]*Person{}
	}
	if s.Progress == nil {
		s.Progress = map[string]map[string]*Progress{}
	}
	if s.List == nil {
		s.List = map[string][]string{}
	}
	ensureOwner(s.Users)
	if s.Config.Name == "" {
		s.Config.Name = "ByCine"
		s.Config.RemoteQuality = 720
	}
	if s.Config.Install == "" {
		s.Config.Install = newID(8)
		s.dirty[0] = true
	}
	if s.Config.NextDevice == 0 {
		s.Config.NextDevice = 1
	}
	return s, nil
}

func loadJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		b, err = os.ReadFile(path + ".copia")
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
	}
	if err != nil {
		return err
	}
	if err = json.Unmarshal(b, v); err != nil {
		log.Printf("%s está dañado (%v); uso la copia", path, err)
		b2, err2 := os.ReadFile(path + ".copia")
		if err2 != nil {
			return err
		}
		return json.Unmarshal(b2, v)
	}
	return nil
}

func writeAtomic(path string, b []byte) error {
	tmp := path + ".nuevo"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if _, e := os.Stat(path); e == nil {
		os.Remove(path + ".copia")
		os.Rename(path, path+".copia")
	}
	return os.Rename(tmp, path)
}

// Los tres métodos siguientes se llaman con el cerrojo de escritura cogido.
func (s *Store) touchMain() { s.dirty[0] = true }
func (s *Store) touchLib()  { s.dirty[1] = true; s.libVer = time.Now().UnixNano() }
func (s *Store) touchUse()  { s.dirty[2] = true }

func (s *Store) flush() {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	type job struct {
		name string
		b    []byte
		i    int
	}
	var jobs []job
	s.Lock()
	for i, v := range []any{&s.mainData, &s.libData, &s.useData} {
		if !s.dirty[i] {
			continue
		}
		b, err := json.Marshal(v)
		if err != nil {
			log.Println("no se pudo preparar el guardado:", err)
			continue
		}
		s.dirty[i] = false
		jobs = append(jobs, job{[]string{"datos.json", "biblioteca.json", "progreso.json"}[i], b, i})
	}
	s.Unlock()
	for _, j := range jobs {
		if err := writeAtomic(filepath.Join(s.dir, j.name), j.b); err != nil {
			log.Println("no se pudo guardar", j.name, err)
			s.Lock()
			s.dirty[j.i] = true
			s.Unlock()
		}
	}
}

func (s *Store) event(user, device, what, ip string) {
	s.Events = append(s.Events, Event{time.Now(), user, device, what, ip})
	if n := len(s.Events); n > 1000 {
		s.Events = append([]Event(nil), s.Events[n-800:]...)
	}
	s.touchMain()
}

func newID(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// shown es la ruta que se le enseña al administrador.
func (f *File) shown() string {
	if f.Show != "" {
		return f.Show
	}
	return f.Path
}

func (s *Store) node(id string) *Node { // con el cerrojo cogido
	for _, n := range s.Config.Nodes {
		if n.ID == id {
			return n
		}
	}
	return nil
}

// whyMissing explica por qué no se puede ver un archivo ahora mismo. Con el cerrojo cogido.
func (s *Store) whyMissing(f *File) string {
	if n := s.node(f.Node); n != nil {
		if nodeOnline(n.ID) {
			return "En el ordenador «" + n.Name + "» no está conectado el disco donde está este vídeo."
		}
		return "El ordenador «" + n.Name + "», donde está este vídeo, está apagado o sin conexión."
	}
	return "El disco donde está este vídeo no está conectado al ordenador."
}

// ensureOwner marca al administrador más antiguo como principal (los datos de la 0.1 no lo tenían).
func ensureOwner(users map[string]*User) {
	var first *User
	for _, u := range users {
		if u.Owner {
			return
		}
		if u.Admin && (first == nil || u.Created.Before(first.Created)) {
			first = u
		}
	}
	if first != nil {
		first.Owner = true
	}
}
