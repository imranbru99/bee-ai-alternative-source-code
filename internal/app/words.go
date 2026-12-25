package app

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/imranbru99/bee-ai-alternative-source-code/internal/platform"
)

// Phrases that clearly speak about suicide, self-harm or acute danger. English only.
var danger = regexp.MustCompile(`(?i)\b(kill(ing)? myself|suicid(e|al)|end(ing)? (my life|it all)|take my (own )?life|want to die|wish i (was|were) dead|better off dead|(don'?t|do not) want to (live|be alive|wake up)|no reason to live|(hurt|harm|cut)(ting|ing)? myself|self[- ]?harm|over-?dos(e|ed|ing)|(he|she|they|someone) (is|are) going to kill me)\b`)

func inDanger(s string) bool { return danger.MatchString(strings.ReplaceAll(s, "’", "'")) }

// clean keeps printable text with line breaks and cuts it to n characters.
func clean(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || r == '\u202e' || r == '\u202d' || r == utf8.RuneError {
			return -1
		}
		return r
	}, strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\r\n", "\n"))
	return strings.TrimSpace(platform.Trunc(n, strings.TrimSpace(s)))
}

// flat is clean without line breaks.
func flat(s string, n int) string {
	return platform.Trunc(n, strings.Join(strings.Fields(clean(s, 100000)), " "))
}

// sentences splits text after . ! ? and at line breaks. A dot inside a number or an
// address does not count.
func sentences(s string) []string {
	out := []string{}
	add := func(x string) {
		if x = strings.Trim(x, " \t-•*"); x != "" {
			out = append(out, x)
		}
	}
	for l := range strings.SplitSeq(s, "\n") {
		from := 0
		for i := 0; i < len(l); i++ {
			if strings.IndexByte(".!?", l[i]) < 0 {
				continue
			}
			for i+1 < len(l) && strings.IndexByte(`.!?")`, l[i+1]) >= 0 {
				i++
			}
			if i+1 < len(l) && l[i+1] == ' ' && !short3(l[from:i]) {
				add(l[from : i+1])
				from = i + 1
			}
		}
		add(l[from:])
	}
	return out
}

// short3 knows the dot of Dr. and Mrs.
func short3(s string) bool {
	return slices.Contains([]string{"Dr", "Mr", "Mrs", "Ms", "Prof", "St", "No"}, s[strings.LastIndexAny(s, " (")+1:])
}

var small = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a an and the to of in on at for from with without by is are was were be been being am i me my mine myself we us our you your he him his she her they them their it its this that these those there here then than so but or if as not no yes do does did done have has had having will would can could should may might must just very really too also about after before again all any some more most much many into out over up down off only own same such what when where which who whom why how because until while during each few other both between through i'm i've i'd i'll it's don't didn't wasn't isn't can't couldn't he's she's we're they're that's there's one two went go got get said say day today yesterday tomorrow morning evening afternoon night still back around like made make first last next new old little lot thing things`) {
		small[w] = true
	}
}

// terms are the words of a text that carry meaning, in lower case.
func terms(s string) []string {
	out := []string{}
	for _, w := range strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(s, "’", "'")), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) && r != '\''
	}) {
		if w = strings.TrimSuffix(strings.Trim(w, "'"), "'s"); w != "" && !small[w] {
			out = append(out, w)
		}
	}
	return out
}

// mark recognises the same statement again, also with other punctuation, case or order of
// words. Only this value is kept of something that was refused.
func mark(kind, s string) string {
	t := terms(s)
	slices.Sort(t)
	t = slices.Compact(t)
	if len(t) == 0 {
		t = []string{strings.ToLower(strings.TrimSpace(s))}
	}
	return platform.Hash(kind + "|" + strings.Join(t, " "))
}

// capital makes the first letter large, also when it changes its length.
func capital(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return string(unicode.ToUpper(r[0])) + string(r[1:])
}

var (
	factEnd = regexp.MustCompile(`(?i)[,;:(]| but | because | so (?:i|we) | and (?:i|we|he|she|they|it) | which | when | while `)
	rel     = `(?:mother|father|mum|mom|dad|sister|brother|wife|husband|partner|son|daughter|friend|neighbour|neighbor|boss|teacher|dentist|doctor|dog|cat|aunt|uncle|cousin|grandmother|grandfather)`
	facts   = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(my ` + rel + ` is (?:called |named )?\p{L}[\p{L}' -]{1,60})`),
		regexp.MustCompile(`(?i)\b(my birthday is .{3,40})`),
		regexp.MustCompile(`(?i)\b(my favou?rite .{3,80} is .{2,80})`),
		regexp.MustCompile(`(?i)\b(i(?:'m| am) allergic to .{3,80})`),
		regexp.MustCompile(`(?i)\b(i work (?:as|at|for|in) .{3,100})`),
		regexp.MustCompile(`(?i)\b(i live (?:in|on|with|near) .{2,100})`),
		regexp.MustCompile(`(?i)\b(i (?:grew up|was born) (?:in|on) .{2,80})`),
		regexp.MustCompile(`(?i)\b(i(?:'m| am) learning .{3,80})`),
		regexp.MustCompile(`(?i)\b(i (?:always|never) .{4,100})`),
		regexp.MustCompile(`(?i)\b(i (?:prefer|can't stand|don't (?:eat|drink|like)) .{3,100})`),
	}
	rememberRe = regexp.MustCompile(`(?i)\bremember (?:that )?((?:i|my|we|our) .{4,150})`)
	vague      = regexp.MustCompile(`(?i)^i (?:prefer|don't like|can't stand) (?:this|that|it|to be)\b`)
)

// factsIn finds statements about the writer. They are suggestions only.
func factsIn(s string) []found {
	out := []found{}
	for _, l := range sentences(strings.ReplaceAll(s, "’", "'")) {
		if strings.HasSuffix(l, "?") {
			continue
		}
		for i, re := range append(slices.Clip(facts), rememberRe) {
			m := re.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			x := m[1]
			if at := factEnd.FindStringIndex(x); at != nil && i < len(facts) {
				x = x[:at[0]]
			}
			x = strings.TrimRight(strings.TrimSpace(x), ".! ")
			if vague.MatchString(x) || utf8.RuneCountInString(x) < 8 {
				continue
			}
			out = append(out, found{Text: "I" + x[1:], Quote: l})
			if x[0] == 'm' || x[0] == 'M' || x[0] == 'w' || x[0] == 'W' || x[0] == 'o' || x[0] == 'O' {
				out[len(out)-1].Text = capital(x)
			}
			break
		}
	}
	return out
}

type found struct{ Text, Quote, Due string }

var (
	todoRe  = regexp.MustCompile(`(?i)(?:^|[,;] |\band |\bbut |\bso )(?:i (?:still )?(?:need|have|want) to|i (?:still )?must|i should|remember to|don't forget to|do not forget to|to ?do:?)\s+(.{3,200})`)
	todoEnd = regexp.MustCompile(`(?i)[;(]| but | because | so that | and (?:i|we|he|she|they|it) `)
	dueRe   = regexp.MustCompile(`(?i)\s*,?\s*\b(?:(today|tonight|tomorrow)|(?:on |by |before |until )?(?:next )?(monday|tuesday|wednesday|thursday|friday|saturday|sunday)|(?:on |by |before |until )(?:the )?(\d{1,2})(?:st|nd|rd|th)? (?:of )?(january|february|march|april|may|june|july|august|september|october|november|december))\b`)
)

// todosIn finds things the writer still wants to do. day is the day of the entry.
func todosIn(s, day string) []found {
	out := []found{}
	for _, l := range sentences(strings.ReplaceAll(s, "’", "'")) {
		m := todoRe.FindStringSubmatch(l)
		if m == nil || strings.HasSuffix(l, "?") {
			continue
		}
		x := m[1]
		if at := todoEnd.FindStringIndex(x); at != nil {
			x = x[:at[0]]
		}
		f := found{Quote: l}
		if d := dueRe.FindStringSubmatchIndex(x); d != nil {
			if f.Due = due(dueRe.FindStringSubmatch(x), day); f.Due != "" {
				x = x[:d[0]] + x[d[1]:]
			}
		}
		x = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(x), ".,! "))
		if utf8.RuneCountInString(x) < 3 {
			continue
		}
		f.Text = capital(x)
		out = append(out, f)
	}
	return out
}

func due(m []string, day string) string {
	base, ok := parseDay(day)
	if !ok {
		return ""
	}
	switch w := strings.ToLower(m[1]); {
	case w == "tomorrow":
		return shift(day, 1)
	case w != "":
		return day
	}
	if w := strings.ToLower(m[2]); w != "" {
		for n := 1; n <= 7; n++ {
			if strings.ToLower(base.AddDate(0, 0, n).Weekday().String()) == w {
				return shift(day, n)
			}
		}
	}
	for y := base.Year(); y < base.Year()+2; y++ {
		if t, err := time.Parse("2 January 2006", m[3]+" "+capital(strings.ToLower(m[4]))+" "+time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC).Format("2006")); err == nil && !t.Before(base) {
			return t.Format(iso)
		}
	}
	return ""
}

var (
	atName  = regexp.MustCompile(`(?:^|[\s(])@(\p{L}[\p{L}\p{M}'-]{1,30})`)
	cueName = regexp.MustCompile(`\b(?:[Ww]ith|[Mm]et|[Ss]aw|[Cc]alled|[Vv]isited|[Pp]honed|[Tt]exted|[Tt]old|[Aa]sked|[Hh]elped|[Tt]hanked)\s+(\p{Lu}\p{Ll}[\p{L}\p{M}'-]{0,29}(?: \p{Lu}\p{Ll}[\p{L}\p{M}'-]{0,29})?)`)
	relName = regexp.MustCompile(`\b[Mm]y ` + rel + ` (?:is (?:called |named )?)?(\p{Lu}\p{Ll}[\p{L}\p{M}'-]{0,29})\b`)
	andName = regexp.MustCompile(`^,? and (\p{Lu}\p{Ll}[\p{L}\p{M}'-]{0,29})\b`)
	noName  = regexp.MustCompile(`^(?:The|This|That|These|Those|My|Our|Your|His|Her|Their|It|He|She|We|They|You|Mum|Mom|Dad|Monday|Tuesday|Wednesday|Thursday|Friday|Saturday|Sunday|January|February|March|April|May|June|July|August|September|October|November|December|English|German|French|Spanish|Italian|Christmas|Easter)\b`)
)

// namesIn finds people: words after @, and names after words such as “with” or “met”.
func namesIn(s string) []string {
	out := []string{}
	add := func(n string) {
		n = strings.TrimSuffix(strings.Trim(n, " '-"), "'s")
		if utf8.RuneCountInString(n) > 1 && !noName.MatchString(n) && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, n) }) {
			out = append(out, n)
		}
	}
	s = strings.ReplaceAll(s, "’", "'")
	for _, m := range atName.FindAllStringSubmatch(s, 20) {
		add(m[1])
	}
	for _, re := range []*regexp.Regexp{cueName, relName} {
		for _, m := range re.FindAllStringSubmatchIndex(s, 20) {
			add(s[m[2]:m[3]])
			if a := andName.FindStringSubmatch(s[m[3]:]); a != nil {
				add(a[1])
			}
		}
	}
	return out
}

// named reports whether a name stands in the text as a whole word, in any case.
func named(text, name string) bool {
	if name == "" {
		return false
	}
	letter := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }
	before := ' '
	for i, r := range text {
		if !letter(before) {
			if rest, ok := cutFold(text[i:], name); ok {
				if n, _ := utf8.DecodeRuneInString(rest); rest == "" || !letter(n) {
					return true
				}
			}
		}
		before = r
	}
	return false
}

// cutFold removes prefix from s in any case. It compares letter by letter, because some
// letters change their length in lower case.
func cutFold(s, prefix string) (string, bool) {
	for _, p := range prefix {
		r, n := utf8.DecodeRuneInString(s)
		if n == 0 || !strings.EqualFold(string(r), string(p)) {
			return "", false
		}
		s = s[n:]
	}
	return s, true
}
