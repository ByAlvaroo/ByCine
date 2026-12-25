package main

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Guess es lo que se deduce del nombre del archivo y de sus carpetas.
type Guess struct {
	Kind    string // movie | show | video
	Name    string
	Year    int
	Season  int
	Episode int
	EpEnd   int
	EpName  string
	Group   string // subcarpeta, para la categoría de "otros vídeos"
}

var (
	reJunk     = regexp.MustCompile(`(?i)(?:^|[\s\[\(\-.,_+])(2160p?|1080[pi]?|720p?|576p|480p|4k|uhd|hdr10\+?|hdr|sdr|dolby ?vision|blu-?ray|b[dr]rip|bdremux|remux|web-?dl|web-?rip|hdtv(?:rip)?|hdrip|dvd-?rip|dvd[59]?|dvdscr|screener|telesync|x26[45]|h\.? ?26[45]|hevc|xvid|divx|10 ?bits?|8 ?bits?|aac|e?-?ac3|dts(?:-?hd)?|truehd|atmos|ddp?5 1|[57][ .]1|castellano|español|espanol|spanish|latino|vose?|multi(?:audio)?|dual|sub(?:s|titulad[ao]s?)?|extended|unrated|remasteri[sz]ad[ao]|remastered|proper|repack|micro ?hd|hdlight|m1080p|amzn|dsnp|hmax|nf web|version extendida|versión extendida|montaje del director|directors? cut|www)(?:$|[\s\]\).,_+\-])`)
	reYear     = regexp.MustCompile(`(?:19|20)\d{2}`)
	reYearPar  = regexp.MustCompile(`[\(\[]((?:19|20)\d{2})[\)\]]`)
	reBrackets = regexp.MustCompile(`\[[^\]]*\]|\{[^}]*\}`)
	reSpaces   = regexp.MustCompile(`\s+`)
	reLead     = regexp.MustCompile(`^\d{1,3}\s*[-.)]\s+`)
	reArticle  = regexp.MustCompile(`(?i)^(.*), (el|la|los|las|the|un|una)$`)
	reGeneric  = regexp.MustCompile(`(?i)^(?:pel[ií]cula|movie|v[ií]deo|video_ts|vts[ _]\d+[ _]\d+|\d{4,}|film|index|title ?\d*|t[ií]tulo ?\d*|)$`)
	reCD       = regexp.MustCompile(`(?i)[\s\-_.\[\(]*(?:cd|disc|disco|parte|part|pt)[\s._-]*([1-9])[\]\)]?\s*$`)

	reEp = []*regexp.Regexp{
		regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s(\d{1,2})[\s._-]*e(\d{1,3})(?:[\s._-]*(?:-|e)[\s._-]*e?(\d{1,3}))?(?:[^0-9]|$)`),
		regexp.MustCompile(`(?i)(?:^|[^a-z0-9])t(\d{1,2})[\s._-]*(?:e|c|cap\.?|x)[\s._-]*(\d{1,3})(?:[^0-9]|$)`),
		regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(\d{1,2})x(\d{1,3})(?:-(?:\d{1,2}x)?(\d{1,3}))?(?:[^0-9]|$)`),
		regexp.MustCompile(`(?i)temporada[\s._-]*(\d{1,2}).*?(?:cap[ií]tulo|episodio|cap\.?|ep\.?)[\s._-]*(\d{1,3})`),
		regexp.MustCompile(`(?i)season[\s._-]*(\d{1,2}).*?(?:episode|ep\.?)[\s._-]*(\d{1,3})`),
		regexp.MustCompile(`(?i)(?:^|[^a-z])cap\.?[\s._-]*(\d{1,2})(\d{2})(?:[^0-9]|$)`),
	}
	reEpOnly    = regexp.MustCompile(`(?i)(?:^|[^a-z])(?:cap[ií]tulo|episodio|episode|cap\.?|ep\.?|e)[\s._-]*(\d{1,3})(?:[^0-9]|$)`)
	reEpLead    = regexp.MustCompile(`^\s*(\d{1,3})(?:[^0-9a-z]|$)`)
	reEpAny     = regexp.MustCompile(`(?:^|[\s\-_.])(\d{1,3})(?:[\s\-_.]|$)`)
	reSeasonDir = regexp.MustCompile(`(?i)^(.*?)[\s\-_.,(\[]*(?:temporada|season|temp\.?)[\s._-]*(\d{1,2})\b`)
	reSeasonOrd = regexp.MustCompile(`(?i)^(.*?)[\s\-_.,(\[]*(\d{1,2})\s*[ªa]\.?\s*temporada`)
	reSeasonS   = regexp.MustCompile(`(?i)^[ts]\s?(\d{1,2})$`)
	reSpecials  = regexp.MustCompile(`(?i)^(?:especiales|specials|extras)$`)
)

func spaced(s string) string {
	s = strings.ReplaceAll(s, "_", " ")
	if !strings.Contains(strings.TrimSpace(s), " ") || strings.Count(s, ".") > 3 {
		s = strings.ReplaceAll(s, ".", " ")
	}
	return reSpaces.ReplaceAllString(s, " ")
}

func tidy(s string) string {
	s = reBrackets.ReplaceAllString(s, " ")
	s = strings.ReplaceAll(s, "()", " ")
	s = reSpaces.ReplaceAllString(s, " ")
	s = strings.Trim(s, " -_.,;:([{+")
	if strings.Count(s, "(") < strings.Count(s, ")") {
		s = strings.TrimRight(s, ") ")
	}
	if m := reArticle.FindStringSubmatch(s); m != nil {
		s = strings.ToUpper(m[2][:1]) + strings.ToLower(m[2][1:]) + " " + m[1]
	}
	return s
}

// cleanTitle separa el título y el año de un nombre de archivo o carpeta.
func cleanTitle(raw string) (string, int) {
	s := strings.TrimSpace(spaced(raw))
	if t := reLead.ReplaceAllString(s, ""); t != "" && reLead.MatchString(s) {
		s = t
	}
	maxY := time.Now().Year() + 1
	cut, year := len(s), 0
	if all := reYearPar.FindAllStringSubmatchIndex(s, -1); len(all) > 0 {
		for i := len(all) - 1; i >= 0; i-- {
			y, _ := strconv.Atoi(s[all[i][2]:all[i][3]])
			if y <= maxY && strings.TrimSpace(s[:all[i][0]]) != "" {
				cut, year = all[i][0], y
				break
			}
		}
	}
	junk := -1
	if m := reJunk.FindStringSubmatchIndex(s); m != nil && strings.TrimSpace(s[:m[2]]) != "" {
		junk = m[2]
	}
	if year == 0 {
		all := reYear.FindAllStringIndex(s, -1)
		for i := len(all) - 1; i >= 0; i-- {
			a, b := all[i][0], all[i][1]
			if a == 0 || (b < len(s) && isAlnum(s[b])) || isAlnum(s[a-1]) {
				continue
			}
			y, _ := strconv.Atoi(s[a:b])
			if y >= 1900 && y <= maxY && strings.Trim(s[:a], " -([.") != "" {
				cut, year = a, y
				break
			}
		}
	}
	if junk >= 0 && junk < cut {
		cut = junk
	}
	name := tidy(s[:cut])
	if name == "" {
		name = tidy(s)
	}
	return name, year
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func seasonDir(name string) (show string, n int, ok bool) {
	t := strings.TrimSpace(spaced(name))
	if reSpecials.MatchString(t) {
		return "", 0, true
	}
	if m := reSeasonS.FindStringSubmatch(t); m != nil {
		n, _ = strconv.Atoi(m[1])
		return "", n, true
	}
	for _, re := range []*regexp.Regexp{reSeasonDir, reSeasonOrd} {
		if m := re.FindStringSubmatch(t); m != nil {
			n, _ = strconv.Atoi(m[2])
			return tidy(m[1]), n, true
		}
	}
	return "", 0, false
}

// guess recibe la ruta relativa a la carpeta importada.
func guess(rel, folderName, kind string) Guess {
	rel = filepath.ToSlash(rel)
	parts := strings.Split(rel, "/")
	base := parts[len(parts)-1]
	base = strings.TrimSuffix(base, filepath.Ext(base))
	dirs := parts[:len(parts)-1]
	flat := spaced(base)

	if kind == "other" {
		g := Guess{Kind: "video", Name: tidy(flat)}
		if g.Name == "" {
			g.Name = base
		}
		if len(dirs) > 0 {
			g.Group = tidy(spaced(dirs[0]))
		}
		return g
	}

	if kind != "movies" {
		var sDir string
		sNum, inSeason := 0, false
		up := len(dirs)
		for i := len(dirs) - 1; i >= 0 && i >= len(dirs)-2; i-- {
			if sh, n, ok := seasonDir(dirs[i]); ok {
				sDir, sNum, inSeason, up = sh, n, true, i
				break
			}
		}
		showFrom := func(prefix string) (string, int) {
			if inSeason {
				if up > 0 {
					return cleanTitle(dirs[up-1])
				}
				if sDir != "" {
					return cleanTitle(sDir)
				}
				if n, y := cleanTitle(prefix); n != "" {
					return n, y
				}
				return cleanTitle(folderName)
			}
			if n, y := cleanTitle(prefix); n != "" && !reGeneric.MatchString(n) {
				return n, y
			}
			if len(dirs) > 0 {
				return cleanTitle(dirs[len(dirs)-1])
			}
			return cleanTitle(folderName)
		}
		mk := func(s, e, end, a, b int) Guess {
			g := Guess{Kind: "show", Season: s, Episode: e, EpEnd: end}
			g.Name, g.Year = showFrom(flat[:a])
			rest := flat[b:]
			if m := reJunk.FindStringSubmatchIndex(rest); m != nil {
				rest = rest[:m[2]]
			}
			g.EpName = tidy(rest)
			return g
		}
		for _, re := range reEp {
			if m := re.FindStringSubmatchIndex(flat); m != nil {
				s, _ := strconv.Atoi(flat[m[2]:m[3]])
				e, _ := strconv.Atoi(flat[m[4]:m[5]])
				end := 0
				if len(m) > 6 && m[6] > 0 {
					end, _ = strconv.Atoi(flat[m[6]:m[7]])
					if end <= e || end > e+5 {
						end = 0
					}
				}
				a := m[2]
				for a > 0 && !strings.ContainsRune(" -_.[(", rune(flat[a-1])) {
					a--
				}
				last := m[5]
				if end > 0 {
					last = m[7]
				}
				return mk(s, e, end, min(a, len(flat)), last)
			}
		}
		if inSeason || kind == "shows" {
			res := []*regexp.Regexp{reEpOnly, reEpLead}
			res = append(res, reEpAny)
			for _, re := range res {
				if m := re.FindStringSubmatchIndex(flat); m != nil {
					e, _ := strconv.Atoi(flat[m[2]:m[3]])
					s := sNum
					if !inSeason {
						s = 1
					}
					g := mk(s, e, 0, m[0], m[3])
					if !inSeason && len(dirs) > 0 {
						g.Name, g.Year = cleanTitle(dirs[0])
					}
					return g
				}
			}
			g := Guess{Kind: "show", Season: max(sNum, 1), EpName: tidy(flat)}
			if inSeason {
				g.Season = sNum
				g.Name, g.Year = showFrom("")
			} else if len(dirs) > 0 {
				g.Name, g.Year = cleanTitle(dirs[0])
			} else {
				g.Name, g.Year = cleanTitle(flat)
			}
			return g
		}
	}

	g := Guess{Kind: "movie"}
	noCD := reCD.ReplaceAllString(flat, "")
	if strings.TrimSpace(noCD) == "" {
		noCD = flat
	}
	// "Parte 2" forma parte del título en muchas películas; solo se quita "CD1", "Disco 1".
	if m := reCD.FindString(flat); m != "" && !regexp.MustCompile(`(?i)cd|disc`).MatchString(m) {
		noCD = flat
	}
	g.Name, g.Year = cleanTitle(noCD)
	if len(dirs) > 0 {
		dn, dy := cleanTitle(dirs[len(dirs)-1])
		if reGeneric.MatchString(g.Name) && dn != "" {
			g.Name, g.Year = dn, dy
		} else if g.Year == 0 && dy != 0 && sameish(dn, g.Name) {
			g.Year = dy
		}
	}
	return g
}

var accents = strings.NewReplacer("á", "a", "à", "a", "ä", "a", "â", "a", "ã", "a", "å", "a", "é", "e", "è", "e", "ë", "e", "ê", "e",
	"í", "i", "ì", "i", "ï", "i", "î", "i", "ó", "o", "ò", "o", "ö", "o", "ô", "o", "õ", "o", "ø", "o", "ú", "u", "ù", "u", "ü", "u", "û", "u",
	"ñ", "n", "ç", "c", "&", " y ", "·", "", "'", "", "’", "", "´", "", "`", "")

// norm deja un texto en minúsculas, sin acentos ni signos, para comparar.
func norm(s string) string {
	s = accents.Replace(strings.ToLower(s))
	var b strings.Builder
	sp := true
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 0x2ff {
			b.WriteRune(r)
			sp = false
		} else if !sp {
			b.WriteByte(' ')
			sp = true
		}
	}
	return strings.TrimSpace(b.String())
}

func sameish(a, b string) bool { return similar(a, b) > 0.75 }

// similar compara dos títulos: 1 = iguales, 0 = nada que ver.
func similar(a, b string) float64 {
	a, b = norm(a), norm(b)
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			c := 1
			if ra[i-1] == rb[j-1] {
				c = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+c)
		}
		prev = cur
	}
	lev := 1 - float64(prev[len(rb)])/float64(max(len(ra), len(rb)))
	wa, wb := strings.Fields(a), strings.Fields(b)
	set := map[string]bool{}
	for _, w := range wa {
		set[w] = true
	}
	hit := 0
	for _, w := range wb {
		if set[w] {
			hit++
			delete(set, w)
		}
	}
	dice := 2 * float64(hit) / float64(len(wa)+len(wb))
	return min(0.97, max(lev, dice))
}
