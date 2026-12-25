package app

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/bee-ai-alternative-source-code/internal/ics"
	"github.com/imranbru99/bee-ai-alternative-source-code/internal/platform"
)

const (
	partSize    = 4 << 20
	maxParts    = 40
	maxJSON     = 64 << 20
	maxImported = 50000
	formatName  = "dogear-1"
)

type archive struct {
	Format   string       `json:"format"`
	Exported string       `json:"exported"`
	Zone     string       `json:"zone"`
	Entries  []archEntry  `json:"entries"`
	Days     []archDay    `json:"days"`
	Facts    []archFind   `json:"facts"`
	Todos    []archFind   `json:"todos"`
	People   []archPerson `json:"people"`
	Habits   []archHabit  `json:"habits"`
}

type archEntry struct {
	N       int64  `json:"n"`
	Day     string `json:"day"`
	At      string `json:"at"`
	Zone    string `json:"zone"`
	NoTime  bool   `json:"no_time,omitempty"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Place   string `json:"place,omitempty"`
	Picture string `json:"picture,omitempty"`
}

type archDay struct {
	Day   string     `json:"day"`
	State string     `json:"summary"`
	By    string     `json:"by,omitempty"`
	Mood  int64      `json:"mood,omitempty"`
	Lines []archLine `json:"lines,omitempty"`
}

type archLine struct {
	Text string  `json:"text"`
	Own  bool    `json:"own"`
	From []int64 `json:"entries"`
}

type archFind struct {
	Text  string `json:"text"`
	State string `json:"state,omitempty"`
	Due   string `json:"due,omitempty"`
	Done  string `json:"done,omitempty"`
}

type archPerson struct {
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
}

type archHabit struct {
	Name    string   `json:"name"`
	Why     string   `json:"why,omitempty"`
	Resting bool     `json:"resting,omitempty"`
	Days    []string `json:"days"`
}

func (s *service) pack(u *self) (*archive, error) {
	db := s.a.DB
	a := &archive{Format: formatName, Exported: u.now.UTC().Format(time.RFC3339), Zone: u.loc.String(), Entries: []archEntry{}, Days: []archDay{}, Facts: []archFind{}, Todos: []archFind{}, People: []archPerson{}, Habits: []archHabit{}}
	es, err := s.entries(u, "1=1 ORDER BY e.day,e.whole DESC,e.at,e.id")
	if err != nil {
		return nil, err
	}
	for _, e := range es {
		x := archEntry{N: e.I("id"), Day: e.S("day"), At: time.Unix(e.I("at"), 0).In(zone(e.S("zone"))).Format(time.RFC3339), Zone: e.S("zone"), NoTime: e.B("whole"), Kind: e.S("kind"), Text: e.S("text"), Place: e.S("place")}
		if e.I("photo") > 0 {
			x.Picture = fmt.Sprintf("pictures/%s-%d.jpg", x.Day, x.N)
		}
		a.Entries = append(a.Entries, x)
	}
	ds, err := db.All("SELECT * FROM days WHERE user_id=? ORDER BY day", u.uid)
	if err != nil {
		return nil, err
	}
	for _, d := range ds {
		x := archDay{Day: d.S("day"), State: d.S("state"), By: d.S("engine"), Mood: d.I("mood")}
		if x.State == "own" || x.By != "" {
			sum, err := s.summary(u, x.Day, nil)
			if err != nil {
				return nil, err
			}
			for _, l := range sum.Lines {
				x.Lines = append(x.Lines, archLine{l.Text, l.Own, append([]int64{}, l.From...)})
			}
		}
		a.Days = append(a.Days, x)
	}
	fs, err := db.All("SELECT * FROM finds WHERE user_id=? AND state<>'new' ORDER BY id", u.uid)
	if err != nil {
		return nil, err
	}
	for _, f := range fs {
		x := archFind{Text: f.S("text"), State: f.S("state"), Due: f.S("due"), Done: f.S("done_day")}
		if f.S("kind") == "fact" {
			a.Facts = append(a.Facts, x)
		} else {
			a.Todos = append(a.Todos, x)
		}
	}
	ps, err := db.All("SELECT * FROM people WHERE user_id=? AND state='kept' ORDER BY name", u.uid)
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		a.People = append(a.People, archPerson{p.S("name"), p.S("note")})
	}
	hs, err := db.All("SELECT h.*,(SELECT group_concat(day) FROM ticks t WHERE t.habit_id=h.id) AS days FROM habits h WHERE h.user_id=? ORDER BY h.id", u.uid)
	if err != nil {
		return nil, err
	}
	for _, h := range hs {
		x := archHabit{Name: h.S("name"), Why: h.S("why"), Resting: h.B("resting"), Days: []string{}}
		if h.S("days") != "" {
			x.Days = strings.Split(h.S("days"), ",")
			slices.Sort(x.Days)
		}
		a.Habits = append(a.Habits, x)
	}
	return a, nil
}

// markdown writes one year as text that can be read here again.
func (s *service) markdown(u *self, a *archive, year string) (string, error) {
	var b strings.Builder
	byDay := map[string][]Row{}
	es, err := s.entries(u, "substr(e.day,1,4)=? ORDER BY e.day,e.whole DESC,e.at,e.id", year)
	if err != nil {
		return "", err
	}
	for _, e := range es {
		byDay[e.S("day")] = append(byDay[e.S("day")], e)
	}
	day := ""
	for _, e := range a.Entries {
		if e.Day[:4] != year {
			continue
		}
		if e.Day != day {
			day = e.Day
			fmt.Fprintf(&b, "# %s %s\n\n", day, say(day, "Monday"))
			sum, err := s.summary(u, day, byDay[day])
			if err != nil {
				return "", err
			}
			for _, l := range sum.Lines {
				b.WriteString("> " + l.Text + "\n")
			}
			if len(sum.Lines) > 0 {
				b.WriteString("\n")
			}
		}
		head := "note"
		if !e.NoTime {
			head = e.At[11:16]
		}
		b.WriteString("## " + head)
		if e.Place != "" {
			b.WriteString(" · " + e.Place)
		}
		b.WriteString("\n\n")
		if e.Picture != "" {
			b.WriteString("![](" + e.Picture + ")\n\n")
		}
		for l := range strings.SplitSeq(e.Text, "\n") {
			if l != "" && strings.IndexByte(`#>!\`, l[0]) >= 0 {
				l = `\` + l
			}
			b.WriteString(l + "\n")
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

var (
	mdDay = regexp.MustCompile(`^#{1,2} (\d{4}-\d{2}-\d{2})\b`)
	mdAt  = regexp.MustCompile(`^#{2,3} (?:(\d{2}:\d{2})|note)(?: · (.*))?$`)
	mdPic = regexp.MustCompile(`^!\[[^\]]*\]\(([^)]+)\)$`)
)

// readMarkdown reads days that start with a heading such as “# 2026-05-04”.
func readMarkdown(s string, u *self) *archive {
	a := &archive{}
	var e *archEntry
	day, body := "", []string{}
	flush := func() {
		if e != nil {
			e.Text = strings.TrimSpace(strings.Join(body, "\n"))
			if e.Text != "" || e.Picture != "" {
				a.Entries = append(a.Entries, *e)
			}
		}
		e, body = nil, nil
	}
	start := func(clock, place string) {
		flush()
		e = &archEntry{N: int64(len(a.Entries) + 1), Day: day, Zone: u.loc.String(), Kind: "note", Place: place, NoTime: clock == ""}
		if clock == "" {
			clock = "12:00"
		}
		if t, ok := moment(day, clock, u.loc, u.turn()); ok {
			e.At = t.Format(time.RFC3339)
		}
	}
	for l := range strings.SplitSeq(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if m := mdDay.FindStringSubmatch(l); m != nil {
			flush()
			day = m[1]
			continue
		}
		if day == "" {
			continue
		}
		if m := mdAt.FindStringSubmatch(l); m != nil {
			start(m[1], m[2])
			continue
		}
		if strings.HasPrefix(l, "> ") && e == nil { // summaries are made again
			continue
		}
		if e == nil {
			if strings.TrimSpace(l) == "" {
				continue
			}
			start("", "")
		}
		if m := mdPic.FindStringSubmatch(l); m != nil && e.Picture == "" {
			e.Picture = m[1]
			continue
		}
		if len(l) > 1 && l[0] == '\\' && strings.IndexByte(`#>!\`, l[1]) >= 0 {
			l = l[1:]
		}
		body = append(body, l)
	}
	flush()
	return a
}

type outcome struct {
	Added, Known, Bad, Pictures, NoPicture int
	Notes                                  []string
}

func (o outcome) String() string {
	t := count(int64(o.Added), "entry", "entries") + " added"
	if o.Known > 0 {
		t += fmt.Sprintf(", %d already there", o.Known)
	}
	if o.Bad > 0 {
		t += fmt.Sprintf(", %d unreadable and left out", o.Bad)
	}
	if o.Pictures > 0 {
		t += ", " + count(int64(o.Pictures), "picture", "pictures")
	}
	if o.NoPicture > 0 {
		t += fmt.Sprintf(", %s left out", count(int64(o.NoPicture), "picture", "pictures"))
	}
	t += "."
	if len(o.Notes) > 0 {
		t += " " + strings.Join(o.Notes, " ")
	}
	return t
}

// unpackArchive adds the content of an archive. An entry that is already there is not added again.
func (s *service) unpackArchive(u *self, a *archive, name string, picture func(string) ([]byte, error)) (o outcome, err error) {
	if len(a.Entries) > maxImported {
		return o, platform.UserError("The file has more than 50,000 entries. Split it first.")
	}
	want := 0
	for _, e := range a.Entries {
		if e.Picture != "" {
			want++
		}
	}
	pictures := want > 0 && picture != nil
	if pictures {
		if err := s.a.Spend(u.ws, "pictures", int64(want)); err != nil {
			var ue platform.UserError
			if !errors.As(err, &ue) {
				return o, err
			}
			pictures = false
			o.Notes = append(o.Notes, "The pictures are more than your plan has left this month.")
		} else {
			defer func() { // only pictures that were really added count
				kept := o.Pictures
				if err != nil {
					kept = 0
				}
				s.a.Meter(u.ws, "pictures", int64(kept-want))
			}()
		}
	}
	// pictures are drawn before the transaction starts, so that nobody waits for it
	type ready struct {
		draft
		n int64
	}
	rs := []ready{}
	for _, e := range a.Entries {
		d, ok := u.fromArchive(e)
		if e.Picture != "" {
			if pictures && ok {
				if b, err := picture(e.Picture); err == nil {
					d.Photo, _ = readPicture(b)
				}
			}
			if d.Photo == nil {
				o.NoPicture++
			}
		}
		if !ok || d.Text == "" && d.Photo == nil {
			o.Bad++
			continue
		}
		rs = append(rs, ready{d, e.N})
	}
	tx, err := s.a.DB.Begin()
	if err != nil {
		return o, err
	}
	defer func() { _ = tx.Rollback() }()
	imp, err := txInsert(tx, "imports", Row{"user_id": u.uid, "name": flat(name, 80), "created_at": platform.Now()})
	if err != nil {
		return o, err
	}
	for _, p := range a.People[:min(len(a.People), 2000)] {
		if n := flat(p.Name, 60); len([]rune(n)) > 1 {
			if _, err := tx.Exec("INSERT INTO people(user_id,name,mark,note,state,created_at) VALUES(?,?,?,?,'kept',?) ON CONFLICT(user_id,mark) DO UPDATE SET state='kept'", u.uid, n, mark("person", n), flat(p.Note, 300), platform.Now()); err != nil {
				return o, err
			}
		}
	}
	ids := map[int64]int64{}
	for _, r := range rs {
		var id int64
		err := tx.QueryRow("SELECT id FROM entries WHERE user_id=? AND day=? AND at=? AND text=? AND place=?", u.uid, r.Day, r.At.Unix(), r.Text, r.Place).Scan(&id)
		if err == nil {
			ids[r.n] = id
			o.Known++
			continue
		} else if !errors.Is(err, sql.ErrNoRows) {
			return o, err
		}
		r.Import, r.Quiet = imp, true
		if id, _, err = s.addTx(tx, u, r.draft); err != nil {
			return o, err
		}
		ids[r.n] = id
		o.Added++
		if r.Photo != nil {
			o.Pictures++
		}
	}
	for _, d := range a.Days[:min(len(a.Days), maxImported)] {
		if _, ok := parseDay(d.Day); !ok || d.Day > u.today() {
			continue
		}
		var n int
		if err := tx.QueryRow("SELECT COUNT(*) FROM days WHERE user_id=? AND day=?", u.uid, d.Day).Scan(&n); err != nil {
			return o, err
		}
		if n > 0 {
			continue
		}
		ls := []line{}
		for _, l := range d.Lines[:min(len(d.Lines), 30)] {
			from := []int64{}
			for _, f := range l.From[:min(len(l.From), 50)] {
				if ids[f] > 0 && !slices.Contains(from, ids[f]) {
					from = append(from, ids[f])
				}
			}
			if t := flat(l.Text, 600); t != "" && (l.Own || len(from) > 0) {
				ls = append(ls, line{t, from, l.Own})
			}
		}
		state, by := "auto", ""
		if d.State == "own" || d.State == "off" {
			state = d.State
		}
		if state == "auto" && len(ls) > 0 {
			by = flat(d.By, 80)
		}
		if by != "" || state != "auto" {
			if err := store(tx, u, d.Day, state, by, ls); err != nil {
				return o, err
			}
		}
		if d.Mood >= 1 && d.Mood <= 5 {
			if _, err := tx.Exec("INSERT INTO days(user_id,day,mood) VALUES(?,?,?) ON CONFLICT(user_id,day) DO UPDATE SET mood=excluded.mood", u.uid, d.Day, d.Mood); err != nil {
				return o, err
			}
		}
	}
	for kind, fs := range map[string][]archFind{"fact": a.Facts, "todo": a.Todos} {
		for _, f := range fs[:min(len(fs), 5000)] {
			t := flat(f.Text, 200)
			if t == "" {
				continue
			}
			r := Row{"state": "kept", "due": "", "done": ""}
			if kind == "todo" {
				if _, ok := parseDay(f.Due); ok {
					r["due"] = f.Due
				}
				if _, ok := parseDay(f.Done); ok && f.State == "done" {
					r["state"], r["done"] = "done", f.Done
				}
			}
			if _, err := tx.Exec("INSERT INTO finds(user_id,kind,text,mark,state,due,done_day,created_at) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING", u.uid, kind, t, mark(kind, t), r.S("state"), r.S("due"), r.S("done"), platform.Now()); err != nil {
				return o, err
			}
		}
	}
	for _, h := range a.Habits[:min(len(a.Habits), 30)] {
		n := flat(h.Name, 60)
		if n == "" {
			continue
		}
		var id int64
		if err := tx.QueryRow("SELECT id FROM habits WHERE user_id=? AND name=?", u.uid, n).Scan(&id); errors.Is(err, sql.ErrNoRows) {
			if id, err = txInsert(tx, "habits", Row{"user_id": u.uid, "name": n, "why": flat(h.Why, 200), "resting": h.Resting, "created_at": platform.Now()}); err != nil {
				return o, err
			}
		} else if err != nil {
			return o, err
		}
		for _, d := range h.Days[:min(len(h.Days), 20000)] {
			if _, ok := parseDay(d); ok && d <= u.today() {
				if _, err := tx.Exec("INSERT INTO ticks(habit_id,user_id,day) VALUES(?,?,?) ON CONFLICT DO NOTHING", id, u.uid, d); err != nil {
					return o, err
				}
			}
		}
	}
	if o.Added > 0 {
		_, err = tx.Exec("UPDATE imports SET n=? WHERE id=?", o.Added, imp)
	} else {
		_, err = tx.Exec("DELETE FROM imports WHERE id=?", imp)
	}
	if err != nil {
		return o, err
	}
	return o, tx.Commit()
}

func (u *self) fromArchive(e archEntry) (draft, bool) {
	d := draft{Text: clean(e.Text, maxText), Place: flat(e.Place, 120), Kind: "note", Zone: u.loc.String(), Day: e.Day, Whole: e.NoTime}
	if slices.Contains([]string{"note", "spoken", "event", "device"}, e.Kind) {
		d.Kind = e.Kind
	}
	if goodZone(e.Zone) {
		d.Zone = e.Zone
	}
	at, err := time.Parse(time.RFC3339, e.At)
	if _, ok := parseDay(e.Day); err != nil || !ok || !dayRe.MatchString(e.Day) || e.Day > u.today() {
		return d, false
	}
	// the day may differ from the calendar by the night hours, not by more
	if n := between(e.Day, dayOf(at, zone(d.Zone), 0)); n < 0 || n > 1 {
		return d, false
	}
	d.At = at
	return d, true
}

// calendar adds the events of a calendar file that lie between two days.
func (s *service) calendar(u *self, b []byte, name, from, to string) (outcome, error) {
	o := outcome{}
	a, _ := moment(from, "00:00", u.loc, 0)
	z, _ := moment(shift(to, 1), "00:00", u.loc, 0)
	res, err := ics.Read(b, a, z, u.loc)
	if err != nil {
		return o, platform.UserError(capital(err.Error()) + ".")
	}
	o.Notes = res.Notes
	tx, err := s.a.DB.Begin()
	if err != nil {
		return o, err
	}
	defer func() { _ = tx.Rollback() }()
	imp, err := txInsert(tx, "imports", Row{"user_id": u.uid, "name": flat(name, 80), "created_at": platform.Now()})
	if err != nil {
		return o, err
	}
	for _, e := range res.Events {
		d := draft{Text: clean(e.Title, 300), Place: flat(e.Place, 120), Kind: "event", Zone: u.loc.String(), At: e.Start, Whole: e.AllDay, Import: imp, Quiet: true, Ref: platform.Hash("calendar:" + e.UID + ":" + e.Key)}
		if d.Text == "" {
			o.Bad++
			continue
		}
		if e.AllDay {
			d.Day = max(e.Start.In(u.loc).Format(iso), from)
			d.At, _ = moment(d.Day, "12:00", u.loc, 0)
		} else {
			d.Day = dayOf(e.Start, u.loc, u.turn())
		}
		if _, fresh, err := s.addTx(tx, u, d); err != nil {
			return o, err
		} else if fresh {
			o.Added++
		} else {
			o.Known++
		}
	}
	if o.Added > 0 {
		_, err = tx.Exec("UPDATE imports SET n=? WHERE id=?", o.Added, imp)
	} else {
		_, err = tx.Exec("DELETE FROM imports WHERE id=?", imp)
	}
	if err != nil {
		return o, err
	}
	return o, tx.Commit()
}

// load finds out what a file is by its content and adds it.
func (s *service) load(u *self, f *os.File, size int64, name, from, to string) (outcome, error) {
	head := make([]byte, 64)
	n, _ := f.ReadAt(head, 0)
	head = bytes.TrimLeft(bytes.TrimPrefix(head[:n], []byte("\xef\xbb\xbf")), " \t\r\n")
	whole := func() ([]byte, error) {
		b, err := io.ReadAll(io.LimitReader(io.NewSectionReader(f, 0, size), maxJSON+1))
		if err == nil && len(b) > maxJSON {
			err = platform.UserError("The file is too large.")
		}
		return bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), err
	}
	const strange = platform.UserError("This is not a journal that can be read here. Use a Dogear export, a Markdown file with dated headings, or a calendar file.")
	switch {
	case bytes.HasPrefix(head, []byte("PK\x03\x04")):
		return s.loadZip(u, f, size, name)
	case len(head) >= 15 && strings.EqualFold(string(head[:15]), "BEGIN:VCALENDAR"):
		b, err := whole()
		if err != nil {
			return outcome{}, err
		}
		return s.calendar(u, b, name, from, to)
	case bytes.HasPrefix(head, []byte("{")):
		b, err := whole()
		if err != nil {
			return outcome{}, err
		}
		a := &archive{}
		if json.Unmarshal(b, a) != nil || a.Format != formatName {
			return outcome{}, strange
		}
		return s.unpackArchive(u, a, name, nil)
	}
	b, err := whole()
	if err != nil {
		return outcome{}, err
	}
	a := readMarkdown(string(b), u)
	if len(a.Entries) == 0 {
		return outcome{}, strange
	}
	return s.unpackArchive(u, a, name, nil)
}

func (s *service) loadZip(u *self, f *os.File, size int64, name string) (outcome, error) {
	const broken = platform.UserError("This archive could not be read.")
	z, err := zip.NewReader(f, size)
	if err != nil {
		return outcome{}, broken
	}
	files := map[string]*zip.File{}
	for _, x := range z.File[:min(len(z.File), 100000)] {
		files[x.Name] = x
	}
	get := func(name string, limit int64) ([]byte, error) { // sizes written in the archive are not trusted
		x := files[name]
		if x == nil {
			return nil, broken
		}
		r, err := x.Open()
		if err != nil {
			return nil, broken
		}
		defer r.Close()
		b, err := io.ReadAll(io.LimitReader(r, limit+1))
		if err != nil || int64(len(b)) > limit {
			return nil, broken
		}
		return b, nil
	}
	b, err := get("journal.json", maxJSON)
	if err != nil {
		return outcome{}, platform.UserError("There is no readable journal.json in this archive.")
	}
	a := &archive{}
	if json.Unmarshal(b, a) != nil || a.Format != formatName {
		return outcome{}, platform.UserError("The journal.json in this archive was not made by Dogear.")
	}
	return s.unpackArchive(u, a, name, func(p string) ([]byte, error) { return get(p, 8<<20) })
}

var idRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (s *service) moveRoutes() {
	db := s.a.DB
	s.mine("GET /app/files", func(u *self, c *ctx) error {
		im, err := db.All("SELECT * FROM imports WHERE user_id=? ORDER BY id DESC LIMIT 20", u.uid)
		if err != nil {
			return err
		}
		years, err := db.All("SELECT DISTINCT substr(day,1,4) AS y FROM entries WHERE user_id=? ORDER BY y DESC", u.uid)
		if err != nil {
			return err
		}
		return s.page(u, c, "files", Row{"Title": "Files and deletion", "Imports": im, "Years": years, "Parcel": platform.Token(16), "From": shift(u.today(), -30), "To": u.today(), "N": db.Int("SELECT COUNT(*) FROM entries WHERE user_id=?", u.uid), "Photos": db.Int("SELECT COUNT(*) FROM photos WHERE user_id=?", u.uid)})
	})
	s.mine("GET /app/files/journal.json", func(u *self, c *ctx) error {
		a, err := s.pack(u)
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Disposition", `attachment; filename="journal-`+u.today()+`.json"`)
		return c.JSON(200, a)
	})
	s.mine("GET /app/files/journal.zip", func(u *self, c *ctx) error {
		a, err := s.pack(u)
		if err != nil {
			return err
		}
		texts, years := map[string]string{}, []string{}
		for _, e := range a.Entries {
			if y := e.Day[:4]; !slices.Contains(years, y) {
				years = append(years, y)
				if texts[y], err = s.markdown(u, a, y); err != nil {
					return err
				}
			}
		}
		c.W.Header().Set("Content-Type", "application/zip")
		c.W.Header().Set("Content-Disposition", `attachment; filename="journal-`+u.today()+`.zip"`)
		z := zip.NewWriter(c.W)
		put := func(name, body string, how uint16) error {
			w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: how, Modified: u.now})
			if err == nil {
				_, err = io.WriteString(w, body)
			}
			return err
		}
		b, err := json.MarshalIndent(a, "", " ")
		if err == nil {
			err = put("journal.json", string(b), zip.Deflate)
		}
		for _, y := range years {
			if err == nil {
				err = put(y+".md", texts[y], zip.Deflate)
			}
		}
		for _, e := range a.Entries {
			if e.Picture == "" || err != nil {
				continue
			}
			var r Row
			if r, err = db.One("SELECT data FROM photos WHERE entry_id=? AND user_id=?", e.N, u.uid); err == nil && r != nil {
				err = put(e.Picture, r.S("data"), zip.Store)
			}
		}
		if err == nil {
			err = z.Close()
		}
		if err != nil { // the download has started, so only breaking it off tells the browser
			panic(http.ErrAbortHandler)
		}
		return nil
	})
	s.mine("POST /app/files/part", func(u *self, c *ctx) error { // large files come in pieces
		id, q := c.R.URL.Query().Get("id"), c.R.URL.Query().Get("n")
		n, err := strconv.Atoi(q)
		if !idRe.MatchString(id) || err != nil || n < 0 || n >= maxParts {
			return c.JSON(400, Row{"error": "The file is too large. The limit is 160 MB."})
		}
		b, err := io.ReadAll(io.LimitReader(c.R.Body, partSize+1))
		if err != nil || len(b) > partSize || len(b) == 0 {
			return c.JSON(400, Row{"error": "A piece of the file did not arrive."})
		}
		if db.Int("SELECT COUNT(*) FROM parcels WHERE user_id=?", u.uid) >= 2*maxParts {
			if _, err := db.Run("DELETE FROM parcels WHERE user_id=? AND id<>?", u.uid, id); err != nil {
				return err
			}
		}
		if _, err := db.Run("INSERT INTO parcels(id,user_id,n,data,created_at) VALUES(?,?,?,?,?) ON CONFLICT(id,n) DO UPDATE SET data=excluded.data WHERE user_id=excluded.user_id", id, u.uid, n, b, platform.Now()); err != nil {
			return err
		}
		return c.JSON(200, Row{"n": n})
	})
	s.mine("POST /app/files/import", func(u *self, c *ctx) error {
		if err := c.R.ParseMultipartForm(8 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
			return platform.UserError("The file is larger than 6 MB. Switch on JavaScript to send it in pieces.")
		}
		from, to := c.F("from"), c.F("to")
		if from == "" && to == "" {
			from, to = shift(u.today(), -30), u.today()
		}
		_, ok1 := parseDay(from)
		_, ok2 := parseDay(to)
		if to = min(to, u.today()); !ok1 || !ok2 || from > to {
			return platform.UserError("Choose the days for the calendar: from an earlier day up to today.")
		}
		f, err := os.CreateTemp(s.a.Cfg.DataDir, "import-*")
		if err != nil {
			return err
		}
		defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()
		name, size := flat(c.F("name"), 80), int64(0)
		if up, h, err := c.R.FormFile("file"); err == nil {
			defer up.Close()
			if size, err = io.Copy(f, up); err != nil {
				return err
			}
			name = flat(h.Filename, 80)
		} else if id := c.F("parcel"); idRe.MatchString(id) {
			for n := range maxParts {
				p, err := db.One("SELECT data FROM parcels WHERE id=? AND user_id=? AND n=?", id, u.uid, n)
				if err != nil {
					return err
				}
				if p == nil {
					break
				}
				k, err := io.WriteString(f, p.S("data"))
				if err != nil {
					return err
				}
				size += int64(k)
			}
			defer func() {
				_ = s.secure(func(tx *sql.Tx) error {
					_, err := tx.Exec("DELETE FROM parcels WHERE user_id=? AND id=?", u.uid, id)
					return err
				})
			}()
			if want := (Row{"n": c.F("size")}).I("n"); want != size {
				return platform.UserError("The file did not arrive completely. Send it again.")
			}
		}
		if size == 0 {
			return platform.UserError("Choose a file.")
		}
		o, err := s.load(u, f, size, name, from, to)
		if err != nil {
			return err
		}
		return c.Go("/app/files", o.String())
	})
	s.mine("POST /app/files/import/{id}/undo", func(u *self, c *ctx) error {
		im, err := db.One("SELECT * FROM imports WHERE id=? AND user_id=?", c.ID("id"), u.uid)
		if err != nil {
			return err
		}
		if im == nil {
			return platform.ErrNotFound
		}
		n, err := s.drop(u, "import_id=?2", im.I("id"))
		if err != nil {
			return err
		}
		if _, err := db.Run("DELETE FROM imports WHERE id=?", im.I("id")); err != nil {
			return err
		}
		return c.Go("/app/files", count(n, "entry", "entries")+" of this import deleted.")
	})
	s.mine("POST /app/files/erase", func(u *self, c *ctx) error {
		if !s.a.Allow(fmt.Sprintf("unlock:%d", u.uid), 8, 10*time.Minute) {
			return platform.UserError("Too many tries. Wait ten minutes.")
		}
		if !platform.CheckPassword(c.User.S("pass"), c.R.FormValue("password")) {
			return platform.UserError("The password is not right. Nothing was deleted.")
		}
		if err := s.erase(u.uid); err != nil {
			return err
		}
		return c.Go("/app", "Your journal is empty. Everything in it was deleted.")
	})
}

// erase deletes a whole journal and rebuilds the file, so that nothing of it stays behind.
func (s *service) erase(uid int64) error {
	if err := s.secure(func(tx *sql.Tx) error {
		qs := []string{}
		for _, t := range []string{"entries", "sentences", "days", "finds", "people", "refused", "ticks", "habits", "shares", "devices", "imports", "parcels", "journals"} {
			qs = append(qs, "DELETE FROM "+t+" WHERE user_id=?1")
		}
		return execAll(tx, append(qs, "DELETE FROM notifications WHERE user_id=?1"), uid)
	}); err != nil {
		return err
	}
	_, err := s.a.DB.ExecContext(context.Background(), "INSERT INTO words(words) VALUES('optimize')")
	return err
}
