package main

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const pbkIter = 310000

func hashPass(pass, salt string) string {
	s, _ := hex.DecodeString(salt)
	k, _ := pbkdf2.Key(sha256.New, pass, s, pbkIter, 32)
	return hex.EncodeToString(k)
}

func (u *User) setPass(p string) {
	u.Salt = newID(16)
	u.Hash = hashPass(p, u.Salt)
}

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// clientIP dice desde dónde llega la petición y si viene de fuera de casa.
func clientIP(r *http.Request) (ip string, remote bool) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	a, err := netip.ParseAddr(host)
	if err != nil {
		return host, true
	}
	a = a.Unmap()
	if a.IsLoopback() {
		// Solo se hace caso a X-Forwarded-For si lo pone un programa de este mismo PC (Tailscale).
		x := r.Header.Get("X-Forwarded-For")
		if x == "" && r.Header.Get("Tailscale-Funnel-Request") == "" {
			return "este PC", false
		}
		parts := strings.Split(x, ",")
		if b, e := netip.ParseAddr(strings.TrimSpace(parts[len(parts)-1])); e == nil {
			b = b.Unmap()
			return b.String(), !(b.IsPrivate() || b.IsLoopback() || b.IsLinkLocalUnicast())
		}
		return "desconocida", true
	}
	return a.String(), !(a.IsPrivate() || a.IsLinkLocalUnicast())
}

// isThisPC exige que el navegador esté en el propio ordenador, sin túneles de por medio.
func isThisPC(r *http.Request) bool {
	ip, _ := clientIP(r)
	h := r.Host
	if x, _, err := net.SplitHostPort(h); err == nil {
		h = x
	}
	return ip == "este PC" && (h == "localhost" || h == "127.0.0.1" || h == "[::1]" || h == "::1")
}

// ---------- Freno a quien prueba contraseñas ----------

type tries struct {
	n     int
	until time.Time
	last  time.Time
}

var guard = struct {
	sync.Mutex
	m map[string]*tries
}{m: map[string]*tries{}}

func guardWait(keys ...string) time.Duration {
	guard.Lock()
	defer guard.Unlock()
	var w time.Duration
	for _, k := range keys {
		if t := guard.m[k]; t != nil {
			w = max(w, time.Until(t.until))
		}
	}
	return w
}

func guardFail(key string, free int) {
	guard.Lock()
	defer guard.Unlock()
	if len(guard.m) > 5000 {
		for k, t := range guard.m {
			if time.Since(t.last) > time.Hour {
				delete(guard.m, k)
			}
		}
	}
	t := guard.m[key]
	if t == nil || time.Since(t.last) > time.Hour {
		t = &tries{}
		guard.m[key] = t
	}
	t.n++
	t.last = time.Now()
	if t.n >= free {
		t.until = time.Now().Add(min(30*time.Second<<min(t.n-free, 6), 15*time.Minute))
	}
}

func guardOK(key string) {
	guard.Lock()
	delete(guard.m, key)
	guard.Unlock()
}

// ---------- Sesiones ----------

type Ctx struct {
	U      User
	D      Device
	Token  string
	IP     string
	Remote bool
}

type apiErr struct {
	Status int
	Code   string
	Msg    string
}

func (e apiErr) Error() string { return e.Msg }

func bad(code, msg string) error { return apiErr{400, code, msg} }

func cookie(w http.ResponseWriter, r *http.Request, name, val string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: val, Path: "/", MaxAge: age, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.Header.Get("X-Forwarded-Proto") == "https"})
}

func getCookie(r *http.Request, n string) string {
	c, err := r.Cookie(n)
	if err != nil {
		return ""
	}
	return c.Value
}

func expired(u *User) bool {
	if u.Limits.Until == "" || u.Admin {
		return false
	}
	t, err := time.ParseInLocation("2006-01-02", u.Limits.Until, time.Local)
	return err == nil && time.Now().After(t.AddDate(0, 0, 1))
}

func session(r *http.Request) (*Ctx, error) {
	tok := getCookie(r, "sesion")
	if tok == "" {
		return nil, apiErr{401, "login", "Inicia sesión"}
	}
	ip, remote := clientIP(r)
	db.Lock()
	defer db.Unlock()
	s := db.Sessions[sha(tok)]
	if s == nil {
		return nil, apiErr{401, "login", "Inicia sesión"}
	}
	u, d := db.Users[s.UserID], db.Devices[s.DeviceID]
	if u == nil || d == nil {
		delete(db.Sessions, s.Token)
		db.touchMain()
		return nil, apiErr{401, "login", "Inicia sesión"}
	}
	now := time.Now()
	if now.Sub(d.Last) > time.Minute || d.IP != ip {
		d.Last, d.IP, d.Remote, s.Last = now, ip, remote, now
		db.touchMain()
	}
	c := &Ctx{*u, *d, s.Token, ip, remote}
	switch {
	case u.Admin:
	case u.Paused:
		return c, apiErr{403, "paused", "Tu cuenta está en pausa. Habla con el administrador."}
	case expired(u):
		return c, apiErr{403, "expired", "Tu acceso ha caducado. Habla con el administrador."}
	case d.Blocked:
		return c, apiErr{403, "blocked", "Este dispositivo está bloqueado."}
	case !d.Approved:
		return c, apiErr{403, "pending", "El administrador tiene que aprobar este dispositivo."}
	}
	return c, nil
}

type devInfo struct {
	Kind   string `json:"kind"`
	Model  string `json:"model"`
	OS     string `json:"os"`
	App    string `json:"app"`
	Screen string `json:"screen"`
}

func clip(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if utf8.RuneCountInString(s) > n {
		s = string([]rune(s)[:n])
	}
	return s
}

func handleLogin(w http.ResponseWriter, r *http.Request, _ *Ctx) (any, error) {
	var in struct {
		Name   string  `json:"name"`
		Pass   string  `json:"pass"`
		Device devInfo `json:"device"`
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	ip, _ := clientIP(r)
	name := strings.ToLower(strings.TrimSpace(in.Name))
	kip, kun := "ip "+ip, "u "+name
	if wt := guardWait(kip, kun); wt > 0 {
		return nil, apiErr{429, "wait", fmt.Sprintf("Demasiados intentos. Espera %d segundos.", int(wt.Seconds())+1)}
	}
	db.RLock()
	var u User
	for _, x := range db.Users {
		if strings.ToLower(x.Name) == name {
			u = *x
		}
	}
	db.RUnlock()
	salt := u.Salt
	if u.ID == "" {
		salt = "00000000000000000000000000000000" // se tarda lo mismo exista o no el usuario
	}
	h := hashPass(in.Pass, salt)
	if u.ID == "" || subtle.ConstantTimeCompare([]byte(h), []byte(u.Hash)) != 1 {
		guardFail(kip, 8)
		guardFail(kun, 12)
		return nil, apiErr{401, "bad", "El usuario o la contraseña no son correctos."}
	}
	guardOK(kip)
	guardOK(kun)

	db.Lock()
	defer db.Unlock()
	if err := openSession(w, r, db.Users[u.ID], in.Device); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// openSession apunta el dispositivo y abre la sesión. Con el cerrojo de escritura cogido.
func openSession(w http.ResponseWriter, r *http.Request, pu *User, dev devInfo) error {
	if pu == nil {
		return apiErr{401, "bad", "El usuario o la contraseña no son correctos."}
	}
	ip, remote := clientIP(r)
	br := getCookie(r, "equipo")
	if len(br) != 32 {
		br = newID(16)
	}
	var d *Device
	n := 0
	for _, x := range db.Devices {
		if x.UserID == pu.ID {
			if x.Browser == br {
				d = x
			}
			if !x.Blocked {
				n++
			}
		}
	}
	if d == nil {
		if m := pu.Limits.MaxDevices; m > 0 && n >= m && !pu.Admin {
			db.event(pu.Name, clip(dev.Model, 40), "intentó entrar desde un dispositivo de más", ip)
			return apiErr{403, "devices", fmt.Sprintf("Esta cuenta ya usa su máximo de dispositivos (%d). El administrador puede quitar uno.", m)}
		}
		d = &Device{ID: newID(6), Num: db.Config.NextDevice, UserID: pu.ID, Browser: br, First: time.Now(), Approved: !pu.Limits.Approve || pu.Admin}
		db.Config.NextDevice++
		db.Devices[d.ID] = d
		what := "entró desde un dispositivo nuevo"
		if !d.Approved {
			what = "pide permiso para un dispositivo nuevo"
		}
		db.event(pu.Name, clip(dev.Model, 40), what, ip)
	}
	d.Kind, d.Model, d.OS, d.App, d.Screen = clip(dev.Kind, 20), clip(dev.Model, 60), clip(dev.OS, 40), clip(dev.App, 40), clip(dev.Screen, 20)
	d.Last, d.IP, d.Remote = time.Now(), ip, remote
	tok := newID(32)
	db.Sessions[sha(tok)] = &Session{sha(tok), pu.ID, d.ID, time.Now(), time.Now()}
	db.touchMain()
	cookie(w, r, "sesion", tok, 400*86400)
	cookie(w, r, "equipo", br, 400*86400)
	return nil
}

func handleLogout(w http.ResponseWriter, r *http.Request, _ *Ctx) (any, error) {
	t := sha(getCookie(r, "sesion"))
	db.Lock()
	delete(db.Sessions, t)
	db.touchMain()
	db.Unlock()
	stopPlays(func(p *Play) bool { return p.Token == t })
	cookie(w, r, "sesion", "", -1)
	return map[string]any{"ok": true}, nil
}

// dropSessions cierra las sesiones que cumplan la condición. Con el cerrojo cogido.
func dropSessions(match func(*Session) bool) {
	for k, s := range db.Sessions {
		if match(s) {
			delete(db.Sessions, k)
		}
	}
	db.touchMain()
}

func handleSetup(w http.ResponseWriter, r *http.Request, c *Ctx) (any, error) {
	var in struct {
		Name string `json:"name"`
		Pass string `json:"pass"`
	}
	if !isThisPC(r) {
		return nil, apiErr{403, "local", "La cuenta de administrador se crea desde el propio ordenador."}
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	in.Name = clip(in.Name, 30)
	if in.Name == "" {
		return nil, bad("name", "Escribe un nombre de usuario.")
	}
	if utf8.RuneCountInString(in.Pass) < 8 {
		return nil, bad("pass", "Tu contraseña de administrador necesita 8 caracteres o más.")
	}
	u := &User{ID: newID(6), Name: in.Name, Admin: true, Owner: true, Created: time.Now(), AudioPref: "es"}
	u.setPass(in.Pass)
	db.Lock()
	defer db.Unlock()
	if len(db.Users) > 0 {
		return nil, bad("done", "La cuenta de administrador ya está creada.")
	}
	db.Users[u.ID] = u
	db.touchMain()
	return map[string]any{"ok": true}, nil
}

func body(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		return bad("json", "La petición no se entiende.")
	}
	return nil
}

// ---------- Invitaciones ----------

// Invite es un enlace de un solo uso con el que alguien entra y elige su contraseña.
type Invite struct {
	Hash    string    `json:"hash"` // del secreto del enlace, que no se guarda
	UserID  string    `json:"user"`
	Expires time.Time `json:"expires"`
}

const inviteDays = 7

// newInvite crea el enlace de un usuario y anula el que tuviera. Con el cerrojo cogido.
func newInvite(uid string) string {
	for k, v := range db.Invites {
		if v.UserID == uid || time.Now().After(v.Expires) {
			delete(db.Invites, k)
		}
	}
	t := newID(16)
	db.Invites[sha(t)] = &Invite{sha(t), uid, time.Now().Add(inviteDays * 24 * time.Hour)}
	db.touchMain()
	return t
}

// invited busca a quién pertenece un enlace. Con el cerrojo cogido.
func invited(r *http.Request, token string) (*User, error) {
	ip, _ := clientIP(r)
	k := "inv " + ip
	if guardWait(k) > 0 {
		return nil, apiErr{429, "wait", "Demasiados intentos. Espera unos minutos."}
	}
	v := db.Invites[sha(token)]
	if v == nil || time.Now().After(v.Expires) || db.Users[v.UserID] == nil {
		guardFail(k, 15)
		return nil, apiErr{404, "invite", "Este enlace ya no vale: caduca a los 7 días y solo sirve una vez. Pide otro."}
	}
	u := db.Users[v.UserID]
	if u.Paused || expired(u) {
		return nil, apiErr{403, "paused", "Esta cuenta no está activa ahora mismo. Habla con quien te mandó el enlace."}
	}
	return u, nil
}

func passMin(u *User) int {
	if u.Admin {
		return 8
	}
	return 6
}

func handleInvite(w http.ResponseWriter, r *http.Request, _ *Ctx) (any, error) {
	var in struct {
		Token  string  `json:"token"`
		Pass   string  `json:"pass"`
		Device devInfo `json:"device"`
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	db.RLock()
	u, err := invited(r, in.Token)
	name, need := "", 0
	if err == nil {
		name, need = u.Name, passMin(u)
	}
	db.RUnlock()
	if err != nil {
		return nil, err
	}
	if in.Pass == "" { // solo pregunta de quién es
		return map[string]any{"name": name, "min": need}, nil
	}
	if utf8.RuneCountInString(in.Pass) < need {
		return nil, bad("pass", fmt.Sprintf("La contraseña necesita %d caracteres o más.", need))
	}
	t := &User{}
	t.setPass(in.Pass)
	db.Lock()
	defer db.Unlock()
	if u, err = invited(r, in.Token); err != nil { // otro pudo usarlo mientras tanto
		return nil, err
	}
	if err := openSession(w, r, u, in.Device); err != nil {
		return nil, err
	}
	u.Salt, u.Hash = t.Salt, t.Hash
	delete(db.Invites, sha(in.Token))
	db.touchMain()
	return map[string]any{"ok": true, "name": u.Name}, nil
}
