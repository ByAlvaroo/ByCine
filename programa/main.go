// ByCine: tu videoteca en tu propio ordenador.
package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var port = 8420

func main() {
	hidden := false
	for _, a := range os.Args[1:] {
		if a == "--oculto" {
			hidden = true
		}
	}
	if v, err := strconv.Atoi(os.Getenv("BYCINE_PUERTO")); err == nil {
		port = v
	}
	home := "http://localhost:" + strconv.Itoa(port)

	if alreadyRunning(home) { // ya estaba abierto: solo se enseña la web
		if !hidden {
			openBrowser(home)
		}
		return
	}
	dir := dataDir()
	os.MkdirAll(dir, 0o700)
	if f, err := os.OpenFile(filepath.Join(dir, "registro.txt"), logFlags(filepath.Join(dir, "registro.txt")), 0o600); err == nil {
		log.SetOutput(io.MultiWriter(f, os.Stderr))
	}
	var err error
	if db, err = openStore(dir); err != nil {
		log.Println(err)
		alert("ByCine", "No se pueden abrir los datos de ByCine:\n"+err.Error()+"\n\nEstán en "+dir)
		os.Exit(1)
	}
	cleanTemp()
	findTools()
	ln, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		log.Println(err)
		alert("ByCine", fmt.Sprintf("Otro programa está usando el puerto %d, así que ByCine no puede arrancar.", port))
		os.Exit(1)
	}
	srv := &http.Server{Handler: routes(), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute, ErrorLog: log.New(io.Discard, "", 0)}
	go srv.Serve(ln)
	go func() { pickEncoder() }()
	go scanLoop()
	go watchSources()
	go playJanitor()
	go func() {
		for range time.Tick(3 * time.Second) {
			db.flush()
		}
	}()
	log.Println("ByCine", version, "en", home)
	quit := func() {
		stopPlays(func(*Play) bool { return true })
		db.flush()
		time.Sleep(700 * time.Millisecond)
		os.Exit(0)
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() { <-sig; quit() }()
	if !hidden {
		openBrowser(home)
	}
	runTray(home, quit)
}

func logFlags(p string) int {
	fl := os.O_CREATE | os.O_WRONLY
	if st, err := os.Stat(p); err == nil && st.Size() > 2<<20 {
		return fl | os.O_TRUNC
	}
	return fl | os.O_APPEND
}

func alreadyRunning(home string) bool {
	c := http.Client{Timeout: 800 * time.Millisecond}
	res, err := c.Get(home + "/api/boot")
	if err != nil {
		return false
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	return res.StatusCode == 200 && strings.Contains(string(b), `"setup"`)
}

// cleanTemp borra restos de conversiones de la última vez.
func cleanTemp() {
	l, _ := filepath.Glob(filepath.Join(os.TempDir(), "bycine-*"))
	for _, d := range l {
		os.RemoveAll(d)
	}
}
