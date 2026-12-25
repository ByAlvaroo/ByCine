package main

import "testing"

func TestGuess(t *testing.T) {
	c := []struct {
		rel, kind, wKind, wName string
		y, s, e                 int
	}{
		{"El Señor de los Anillos - La comunidad del anillo (2001) [BluRay 1080p][Castellano].mkv", "auto", "movie", "El Señor de los Anillos - La comunidad del anillo", 2001, 0, 0},
		{"Blade.Runner.2049.2017.1080p.BluRay.x264.mkv", "auto", "movie", "Blade Runner 2049", 2017, 0, 0},
		{"2012.2009.720p.mkv", "auto", "movie", "2012", 2009, 0, 0},
		{"1917 (2019).mp4", "auto", "movie", "1917", 2019, 0, 0},
		{"2012.1080p.mkv", "auto", "movie", "2012", 0, 0, 0},
		{"01 - Harry Potter y la piedra filosofal (2001).avi", "auto", "movie", "Harry Potter y la piedra filosofal", 2001, 0, 0},
		{"Orfanato, El [DVDRip].avi", "auto", "movie", "El Orfanato", 0, 0, 0},
		{"Interstellar (2014)/movie.mkv", "auto", "movie", "Interstellar", 2014, 0, 0},
		{"Dune Parte 2 (2024).mkv", "auto", "movie", "Dune Parte 2", 2024, 0, 0},
		{"Gladiator CD1.avi", "auto", "movie", "Gladiator", 0, 0, 0},
		{"Campeones.mkv", "auto", "movie", "Campeones", 0, 0, 0},
		{"Se7en.1995.mkv", "auto", "movie", "Se7en", 1995, 0, 0},
		{"Ocho apellidos vascos [HDTV][www.pagina.com].avi", "auto", "movie", "Ocho apellidos vascos", 0, 0, 0},
		{"Breaking.Bad.S01E02.1080p.WEB-DL.mkv", "auto", "show", "Breaking Bad", 0, 1, 2},
		{"La Casa de Papel 1x03 - Errar al disparar.mp4", "auto", "show", "La Casa de Papel", 0, 1, 3},
		{"Series/Aquí no hay quien viva/Temporada 2/05 - Érase un hijo.avi", "auto", "show", "Aquí no hay quien viva", 0, 2, 5},
		{"El Ministerio del Tiempo [HDTV][Cap.103][Castellano].avi", "auto", "show", "El Ministerio del Tiempo", 0, 1, 3},
		{"Friends/Season 10/Friends - 10x17-18 - The Last One.mkv", "auto", "show", "Friends", 0, 10, 17},
		{"Los Simpson T05E12.mp4", "auto", "show", "Los Simpson", 0, 5, 12},
		{"Doctor Who (2005)/Temporada 1/Capítulo 4.mkv", "auto", "show", "Doctor Who", 2005, 1, 4},
		{"The Office - Temporada 3/The Office 07.mkv", "auto", "show", "The Office", 0, 3, 7},
		{"Heidi/Heidi 12.avi", "shows", "show", "Heidi", 0, 1, 12},
		{"Heidi/12 Heidi en la montaña.avi", "shows", "show", "Heidi", 0, 1, 12},
		{"Verano 2023/playa.mp4", "other", "video", "playa", 0, 0, 0},
		{"Pelicula 1920x1080.mkv", "auto", "movie", "Pelicula 1920x1080", 0, 0, 0},
	}
	for _, x := range c {
		g := guess(x.rel, "Vídeos", x.kind)
		if g.Kind != x.wKind || g.Name != x.wName || g.Year != x.y || g.Season != x.s || g.Episode != x.e {
			t.Errorf("%s\n   -> %+v\n   quería %s %q %d %dx%d", x.rel, g, x.wKind, x.wName, x.y, x.s, x.e)
		}
	}
}
