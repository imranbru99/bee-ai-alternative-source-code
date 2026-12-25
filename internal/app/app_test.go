package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imranbru99/bee-ai-alternative-source-code/internal/platform"
	"github.com/imranbru99/bee-ai-alternative-source-code/web"
)

func start(t *testing.T) (*service, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	cfg, err := platform.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.DataDir, cfg.AllowPrivateNet = dir, true
	a, err := platform.New(cfg, Brand, web.FS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.DB.Close() })
	s := newService(a)
	if err := s.setup(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Insert("workspaces", Row{"id": 1, "name": "W", "plan": "free", "created_at": 1}); err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func person(t *testing.T, s *service, name, tz string, now time.Time) *self {
	t.Helper()
	id, err := s.a.DB.Insert("users", Row{"name": name, "email": name + "@example.test", "pass": "x", "timezone": tz, "status": "active", "created_at": 1})
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.self(Row{"id": id, "name": name, "timezone": tz}, 1)
	if err != nil {
		t.Fatal(err)
	}
	u.now = now
	return u
}

func put(t *testing.T, s *service, u *self, day, clock, text string) int64 {
	t.Helper()
	at, ok := moment(day, clock, u.loc, u.turn())
	if !ok {
		t.Fatal("moment")
	}
	id, _, err := s.add(u, draft{Text: text, Day: day, At: at})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestDays(t *testing.T) {
	for _, x := range []struct {
		when, zone string
		turn       int
		want       string
	}{
		{"2026-03-10T23:30:00Z", "UTC", 3, "2026-03-10"},
		{"2026-03-11T02:59:59Z", "UTC", 3, "2026-03-10"},
		{"2026-03-11T03:00:00Z", "UTC", 3, "2026-03-11"},
		{"2026-03-11T02:59:59Z", "UTC", 0, "2026-03-11"},
		{"2026-12-31T20:00:00Z", "Pacific/Auckland", 3, "2027-01-01"},
		{"2027-01-01T08:00:00Z", "Pacific/Honolulu", 3, "2026-12-31"},
		{"2026-03-29T00:59:00Z", "Europe/Berlin", 3, "2026-03-28"}, // 01:59, just before the clocks jump
		{"2026-03-29T01:00:00Z", "Europe/Berlin", 3, "2026-03-29"}, // 03:00, right after
		{"2026-10-25T01:30:00Z", "Europe/Berlin", 3, "2026-10-24"}, // second 02:30
	} {
		if got := dayOf(at(x.when), zone(x.zone), x.turn); got != x.want {
			t.Errorf("%s in %s: %s, want %s", x.when, x.zone, got, x.want)
		}
	}
	// a day and a time lead back to the same day, on every day of a year with clock changes
	for _, z := range []string{"Europe/Berlin", "America/New_York", "Australia/Lord_Howe", "Asia/Dhaka", "America/Santiago"} {
		for d := "2026-01-01"; d < "2027-01-01"; d = shift(d, 1) {
			for _, c := range []string{"00:10", "01:30", "02:30", "03:05", "12:00", "23:59"} {
				m, ok := moment(d, c, zone(z), 3)
				if !ok {
					t.Fatal(d, c)
				}
				got := dayOf(m, zone(z), 3)
				if c != "02:30" && c != "01:30" && got != d || got < d || got > shift(d, 1) {
					t.Errorf("%s %s in %s became %s", d, c, z, got)
				}
			}
		}
	}
	if monday("2026-12-27") != "2026-12-21" || monday("2026-12-21") != "2026-12-21" || monthEnd("2028-02-10") != "2028-02-29" || between("2026-03-28", "2026-03-30") != 2 {
		t.Error("calendar arithmetic")
	}
}

func TestLateAndTravel(t *testing.T) {
	s, _ := start(t)
	u := person(t, s, "Ada", "Asia/Dhaka", at("2026-05-04T12:00:00Z"))
	put(t, s, u, "2026-05-01", "09:00", "Tea on the roof.")
	u.loc = zone("America/New_York") // the person travels; written entries keep their clock
	put(t, s, u, "2026-05-04", "07:30", "Bagel by the river.")
	put(t, s, u, "2026-05-01", "08:00", "A late note about the first of May.")
	es, err := s.entries(u, "e.day=? ORDER BY e.at", "2026-05-01")
	if err != nil || len(es) != 2 {
		t.Fatal(err, len(es))
	}
	if es[0].S("Clock") != "09:00" || es[0].S("Away") != "Dhaka time" || es[1].S("Clock") != "08:00" || es[1].S("Away") != "" {
		t.Errorf("clocks: %v %v / %v", es[0]["Clock"], es[0]["Away"], es[1]["Clock"])
	}
	d := draft{Day: "2026-04-20"}
	if err := s.when(u, &d, "", u.loc); err != nil || !d.Whole {
		t.Error("an earlier day without a time has no clock time")
	}
	d.Day = "2026-05-05"
	if s.when(u, &d, "", u.loc) == nil {
		t.Error("tomorrow accepted")
	}
}

func TestLetters(t *testing.T) {
	// İ and Ⱥ change their length in lower case, K (Kelvin) is three bytes
	for _, x := range []struct {
		text, name string
		want       bool
	}{
		{"İİİ then met İpek at noon", "İpek", true}, {"ȺȺȺ Ⱥda came", "ⱥda", true}, {"Karl and \u212Aarl", "karl", true}, {"Annabel", "Anna", false}, {"with Anna.", "ANNA", true}, {"", "x", false}, {"José came", "Jos", false},
	} {
		if named(x.text, x.name) != x.want {
			t.Errorf("%q in %q", x.name, x.text)
		}
	}
	long := strings.Repeat("İȺ\u212A ", 300) + ". I need to call İpek tomorrow. My sister is called Ⱥda. My birthday is on 3 May."
	for i := range 40 {
		_ = factsIn(long[i:])
		_ = todosIn(long[i:], "2026-05-04")
		_ = namesIn(long[i:])
		_ = inDanger(long[i:])
	}
	if f := todosIn(long, "2026-05-04"); len(f) != 1 || f[0].Text != "Call İpek" || f[0].Due != "2026-05-05" {
		t.Errorf("to-do: %+v", f)
	}
	if clean("a\u202eb\x00c", 10) != "abc" || flat(" a \n b ", 10) != "a b" {
		t.Error("cleaning")
	}
}

func TestSuggestions(t *testing.T) {
	s, _ := start(t)
	u := person(t, s, "Ada", "UTC", at("2026-05-10T12:00:00Z"))
	text := "I work as a gardener, mostly. Met Bruno at the gate. I need to buy twine by Friday."
	put(t, s, u, "2026-05-04", "09:00", text)
	n := func(q string) int64 { return s.a.DB.Int("SELECT COUNT(*) FROM "+q+" AND user_id=?", u.uid) }
	if n("finds WHERE state='new'") != 2 || n("people WHERE state='new'") != 1 {
		t.Fatal("suggestions", n("finds WHERE 1"), n("people WHERE 1"))
	}
	if s.a.DB.Int("SELECT COUNT(*) FROM finds WHERE due='2026-05-08' AND text='Buy twine'") != 1 {
		t.Error("date of the to-do")
	}
	for _, f := range []string{"I work as a gardener", "Buy twine"} {
		kind := "fact"
		if f == "Buy twine" {
			kind = "todo"
		}
		if _, err := s.a.DB.Run("INSERT INTO refused(user_id,mark) VALUES(?,?)", u.uid, mark(kind, f)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.a.DB.Run("INSERT INTO refused(user_id,mark) VALUES(?,?)", u.uid, mark("person", "Bruno")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.a.DB.Run("DELETE FROM finds"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.a.DB.Run("DELETE FROM people"); err != nil {
		t.Fatal(err)
	}
	put(t, s, u, "2026-05-05", "09:00", "i work as a GARDENER! met Bruno again. I must buy twine.")
	if n("finds WHERE 1") != 0 || n("people WHERE 1") != 0 {
		t.Error("a refused suggestion came back")
	}
	if b, _ := s.a.DB.One("SELECT group_concat(mark) AS m FROM refused"); strings.Contains(strings.ToLower(b.S("m")), "gardener") {
		t.Error("refused words are stored")
	}
}

// readable looks for a word in every database file.
func readable(t *testing.T, dir, word string) bool {
	t.Helper()
	fs, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fs {
		if st, err := os.Stat(f); err != nil || st.IsDir() {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(bytes.ToLower(b), []byte(strings.ToLower(word))) {
			return true
		}
	}
	return false
}

func TestDeletion(t *testing.T) {
	s, dir := start(t)
	u := person(t, s, "Ada", "UTC", at("2026-05-10T12:00:00Z"))
	b := person(t, s, "Ben", "UTC", u.now)
	put(t, s, b, "2026-05-04", "10:00", "Quartzfish belongs to Ben.")
	fill := func() int64 {
		id := put(t, s, u, "2026-05-04", "09:00", "Met Xanthippe by the zebrafinch cage. I need to feed the zebrafinch. I never forget a zebrafinch song.")
		put(t, s, u, "2026-05-04", "11:00", "Plain bread for lunch.")
		p, err := readPicture(pic(t, 60, 40))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.a.DB.Insert("photos", Row{"user_id": u.uid, "entry_id": id, "w": p.w, "h": p.h, "data": p.data}); err != nil {
			t.Fatal(err)
		}
		tx, err := s.a.DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if err := store(tx, u, "2026-05-04", "auto", "m", []line{{Text: "You met Xanthippe near a zebrafinch.", From: []int64{id}}}); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		sh, err := s.a.DB.Insert("shares", Row{"user_id": u.uid, "workspace_id": 1, "day": "2026-05-04", "hash": "h", "until": 1 << 40, "created_at": 1})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.a.DB.Run("INSERT INTO shared_entries(share_id,entry_id) VALUES(?,?)", sh, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	check := func(how string) {
		t.Helper()
		for _, q := range []string{"photos", "sentences", "finds", "shares", "people"} {
			if n := s.a.DB.Int("SELECT COUNT(*) FROM "+q+" WHERE user_id=?", u.uid); n != 0 {
				t.Errorf("%s left %d in %s", how, n, q)
			}
		}
		if s.a.DB.Int("SELECT COUNT(*) FROM shared_entries")+s.a.DB.Int("SELECT COUNT(*) FROM mentions")+s.a.DB.Int("SELECT COUNT(*) FROM sources") != 0 {
			t.Errorf("%s left links", how)
		}
		if s.a.DB.Int("SELECT COUNT(*) FROM words WHERE words MATCH 'zebrafinch'") != 0 {
			t.Errorf("%s left search words", how)
		}
		for _, w := range []string{"zebrafinch", "xanthippe"} {
			if readable(t, dir, w) {
				t.Errorf("%s left %q readable in a file", how, w)
			}
		}
	}
	id := fill()
	if !readable(t, dir, "zebrafinch") {
		t.Fatal("the check for readable words does not see them")
	}
	if n, err := s.drop(u, "id=?2", id); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	check("deleting an entry")
	if s.a.DB.Int("SELECT COUNT(*) FROM entries WHERE user_id=?", u.uid) != 1 {
		t.Error("the other entry is gone too")
	}
	fill()
	if err := s.dropDay(u, "2026-05-04"); err != nil {
		t.Fatal(err)
	}
	check("deleting a day")
	fill()
	pid, err := s.keepPerson(u, s.a.DB.Int("SELECT id FROM people WHERE user_id=?", u.uid), "Xanthippe", "")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.a.DB.One("SELECT * FROM people WHERE id=?", pid)
	if n, err := s.forget(u, p, true); err != nil || n != 1 {
		t.Fatal("person", n, err)
	}
	check("deleting a person")
	fill()
	if err := s.erase(u.uid); err != nil {
		t.Fatal(err)
	}
	check("deleting everything")
	if s.a.DB.Int("SELECT COUNT(*) FROM entries WHERE user_id=?", b.uid) != 1 || s.a.DB.Int("SELECT COUNT(*) FROM words WHERE words MATCH 'quartzfish'") != 1 {
		t.Error("another person lost something")
	}
}

func pic(t *testing.T, w, h int) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			im.Set(x, y, color.RGBA{uint8(255 * (1 - min(1, x*2/w))), 0, uint8(255 * min(1, x*2/w)), 255}) // left red, right blue
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, im, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// tagged adds an Exif block with an orientation and a place.
func tagged(b []byte, turn uint16, order binary.ByteOrder) []byte {
	mark := "MM"
	if order == binary.LittleEndian {
		mark = "II"
	}
	var x bytes.Buffer
	x.WriteString("Exif\x00\x00" + mark)
	for _, v := range []any{uint16(42), uint32(8), uint16(2), uint16(0x0112), uint16(3), uint32(1), turn, uint16(0), uint16(0x8825), uint16(4), uint32(1), uint32(38), uint32(0)} {
		_ = binary.Write(&x, order, v)
	}
	x.WriteString("GPS 52.5163 N 13.3777 E")
	out := append([]byte{}, b[:2]...)
	out = append(out, 0xff, 0xe1, byte((x.Len()+2)>>8), byte(x.Len()+2))
	return append(append(out, x.Bytes()...), b[2:]...)
}

func TestPictures(t *testing.T) {
	src := pic(t, 80, 40)
	for _, o := range []binary.ByteOrder{binary.BigEndian, binary.LittleEndian} {
		p, err := readPicture(tagged(src, 6, o))
		if err != nil {
			t.Fatal(err)
		}
		if p.w != 40 || p.h != 80 {
			t.Errorf("turned picture is %dx%d", p.w, p.h)
		}
		if bytes.Contains(p.data, []byte("GPS")) || bytes.Contains(p.data, []byte("Exif")) {
			t.Error("the place is still in the picture")
		}
		im, err := jpeg.Decode(bytes.NewReader(p.data))
		if err != nil {
			t.Fatal(err)
		}
		if r, _, b, _ := im.At(20, 8).RGBA(); r < b { // turned to the right, the left side is on top
			t.Error("turned the wrong way")
		}
	}
	if p, err := readPicture(pic(t, 3200, 100)); err != nil || p.w != 1600 || p.h != 50 {
		t.Error("large picture", err)
	}
	var bomb bytes.Buffer
	if err := png.Encode(&bomb, image.NewGray(image.Rect(0, 0, 8000, 6000))); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"text": []byte("hello"), "svg": []byte(`<svg onload="x()"/>`), "html": []byte("<html>"), "cut": src[:len(src)/2], "bomb": bomb.Bytes(), "empty": nil, "head": {0xff, 0xd8, 0xff, 0xe1, 0xff, 0xff}} {
		if _, err := readPicture(b); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	x := tagged(src, 6, binary.BigEndian)
	for i := range min(len(x), 400) { // broken headers must not break anything
		y := bytes.Clone(x)
		y[i] ^= 0xff
		_ = orientation(y)
		_ = orientation(y[:i])
	}
}

func TestRoundTrip(t *testing.T) {
	s, _ := start(t)
	now := at("2026-05-10T12:00:00Z")
	u := person(t, s, "Ada", "Europe/Berlin", now)
	id := put(t, s, u, "2026-05-04", "09:00", "# not a heading\n> not a quote\n![no](picture)\n\\ slash\nMet Mila — İstanbul")
	put(t, s, u, "2026-05-04", "01:15", "After midnight")
	if _, _, err := s.add(u, draft{Text: "No time", Day: "2026-05-04", At: at("2026-05-04T10:00:00Z"), Whole: true, Place: "Home"}); err != nil {
		t.Fatal(err)
	}
	tx, _ := s.a.DB.Begin()
	if err := store(tx, u, "2026-05-04", "own", "", []line{{"My words", nil, true}, {"From it", []int64{id}, false}}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	a, err := s.pack(u)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(a)
	v := person(t, s, "Eve", "Asia/Dhaka", now)
	for i, want := range []outcome{{Added: 3}, {Known: 3}} {
		back := &archive{}
		if err := json.Unmarshal(b, back); err != nil {
			t.Fatal(err)
		}
		if o, err := s.unpackArchive(v, back, "x", nil); err != nil || o.Added != want.Added || o.Known != want.Known {
			t.Fatal(i, o, err)
		}
	}
	c, err := s.pack(v)
	if err != nil {
		t.Fatal(err)
	}
	for i := range a.Entries {
		x, y := a.Entries[i], c.Entries[i]
		if x.N, y.N = 0, 0; x != y {
			t.Errorf("entry changed:\n%+v\n%+v", x, y)
		}
	}
	if len(c.Days) != 1 || c.Days[0].State != "own" || len(c.Days[0].Lines) != 2 || len(c.Days[0].Lines[1].From) != 1 {
		t.Errorf("days: %+v", c.Days)
	}
	// the Markdown can be read as well
	md, err := s.markdown(u, a, "2026")
	if err != nil {
		t.Fatal(err)
	}
	w := person(t, s, "Kim", "Europe/Berlin", now)
	m := readMarkdown(md, w)
	if len(m.Entries) != 3 {
		t.Fatalf("%d entries in\n%s", len(m.Entries), md)
	}
	for i := range a.Entries {
		if x, y := a.Entries[i], m.Entries[i]; x.Text != y.Text || x.Day != y.Day || x.NoTime != y.NoTime || x.Place != y.Place || !x.NoTime && x.At != y.At {
			t.Errorf("Markdown changed:\n%+v\n%+v", x, y)
		}
	}
}

func file(t *testing.T, b []byte) (*os.File, int64) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	if _, err := f.Write(b); err != nil {
		t.Fatal(err)
	}
	return f, int64(len(b))
}

func TestHostileFiles(t *testing.T) {
	s, _ := start(t)
	u := person(t, s, "Ada", "UTC", at("2026-05-10T12:00:00Z"))
	load := func(b string) (outcome, error) {
		f, n := file(t, []byte(b))
		return s.load(u, f, n, "x", "2026-04-01", "2026-05-10")
	}
	pack := func(files map[string]string) string {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for n, x := range files {
			w, _ := z.Create(n)
			_, _ = w.Write([]byte(x))
		}
		_ = z.Close()
		return b.String()
	}
	for name, b := range map[string]string{"empty": "", "binary": "\x00\x01\x02", "other json": `{"a":1}`, "deep json": strings.Repeat("[", 100000), "deep object": strings.Repeat(`{"a":`, 50000), "zip": "PK\x03\x04broken", "zip without journal": pack(map[string]string{"a.txt": "x"}), "zip bomb": pack(map[string]string{"journal.json": strings.Repeat(" ", 70<<20)}), "html": "<script>alert(1)</script>"} {
		if o, err := load(b); err == nil {
			t.Errorf("%s accepted: %+v", name, o)
		}
	}
	bad := `{"format":"dogear-1","entries":[
	{"n":1,"day":"2026-05-04","at":"2026-05-04T09:00:00Z","text":"Good"},
	{"n":2,"day":"2999-01-01","at":"2999-01-01T09:00:00Z","text":"Future"},
	{"n":3,"day":"2026-05-04","at":"2020-01-01T09:00:00Z","text":"Wrong moment"},
	{"n":4,"day":"nonsense","at":"x","text":"Broken"},
	{"n":5,"day":"2026-05-03","at":"2026-05-03T09:00:00Z","zone":"../../etc/passwd","kind":"<b>","text":"Odd \u0000zone","picture":"../../etc/passwd"}],
	"days":[{"day":"2026-05-04","summary":"own","mood":99,"lines":[{"text":"Points elsewhere","entries":[1,4242]}]}],
	"habits":[{"name":"","days":["x"]},{"name":"Walk","days":["2026-05-04","2999-01-01","x"]}],"todos":[{"text":"Pay","due":"soon"}]}`
	for i, b := range []string{bad, pack(map[string]string{"journal.json": bad, "../../etc/passwd": "not a picture"})} {
		o, err := load(b)
		if err != nil || o.Bad != 3 || i == 0 && o.Added != 2 || i == 1 && o.Known != 2 {
			t.Errorf("%d: %+v %v", i, o, err)
		}
	}
	if s.a.DB.Int("SELECT COUNT(*) FROM entries WHERE zone='UTC' AND kind='note'") != 2 || s.a.DB.Int("SELECT COUNT(*) FROM sources") != 1 || s.a.DB.Int("SELECT COUNT(*) FROM days WHERE mood>5") != 0 || s.a.DB.Int("SELECT COUNT(*) FROM ticks") != 1 {
		t.Error("bad values were kept")
	}
	cal := func(x string) string { return "BEGIN:VCALENDAR\r\n" + x + "END:VCALENDAR\r\n" }
	ev := func(uid, start, more string) string {
		return "BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTART:" + start + "\r\nSUMMARY:Dentist <b>\r\n" + more + "END:VEVENT\r\n"
	}
	o, err := load(cal(ev("a", "20260504T090000Z", "") + ev("b", "20990504T090000Z", "") + ev("c", "20260501T080000Z", "RRULE:FREQ=SECONDLY\r\n") + ev("d", "19000101T080000Z", "RRULE:FREQ=DAILY;INTERVAL=999999999\r\n")))
	if err != nil || o.Added < 1 || o.Added > 2100 {
		t.Errorf("calendar: %+v %v", o, err)
	}
	if s.a.DB.Int("SELECT COUNT(*) FROM entries WHERE kind='event' AND day>'2026-05-10'") != 0 {
		t.Error("events after the chosen days")
	}
	n := s.a.DB.Int("SELECT COUNT(*) FROM entries")
	if o, err := load(cal(ev("a", "20260504T090000Z", ""))); err != nil || o.Known != 1 || s.a.DB.Int("SELECT COUNT(*) FROM entries") != n {
		t.Error("the same event came twice", o, err)
	}
}

func TestSummaryStays(t *testing.T) {
	s, _ := start(t)
	u := person(t, s, "Ada", "UTC", at("2026-05-10T12:00:00Z"))
	a := put(t, s, u, "2026-05-04", "09:00", "Heron on the jetty.")
	put(t, s, u, "2026-05-04", "12:00", "Lunch with Mila in the yard.")
	es, _ := s.entries(u, "e.day=?", "2026-05-04")
	d, err := s.summary(u, "2026-05-04", es)
	if err != nil || len(d.Lines) != 2 || len(d.Lines[0].From) != 1 {
		t.Fatalf("%+v %v", d, err)
	}
	during, body, calls := func() {}, "", 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		during()
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": body}}}})
	}))
	defer srv.Close()
	if _, err := s.a.DB.Run("UPDATE workspaces SET llm_base=?,llm_model='m' WHERE id=1", srv.URL); err != nil {
		t.Fatal(err)
	}
	m := s.model(1)
	if _, ok := s.helper(u); ok {
		t.Fatal("the model is in use without an agreement")
	}
	u.set["helper"], u.set["helper_ws"] = host(m), int64(1)
	if _, ok := s.helper(u); !ok {
		t.Fatal("agreement not recognised")
	}
	body = fmt.Sprintf(`{"lines":[{"text":"You saw a heron.","entries":[%d,999]},{"text":"Invented.","entries":[999]}],"facts":[{"text":"I like herons","entry":%d}],"todos":[]}`, a, a)
	if err := s.write(context.Background(), u, m, "2026-05-04", true); err != nil {
		t.Fatal(err)
	}
	if d, _ = s.summary(u, "2026-05-04", es); len(d.Lines) != 1 || d.Engine != "m" || len(d.Lines[0].From) != 1 {
		t.Errorf("sentence without a source kept: %+v", d)
	}
	own := func(text string) {
		tx, err := s.a.DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if err := store(tx, u, "2026-05-04", "own", "", []line{{text, nil, true}}); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	own("My first version")
	during = func() { own("My second version") } // corrected while the model writes
	if err := s.write(context.Background(), u, m, "2026-05-04", true); err != changedMeanwhile {
		t.Error("written over a correction:", err)
	}
	during = func() { put(t, s, u, "2026-05-04", "13:00", "One more") }
	_ = s.write(context.Background(), u, m, "2026-05-04", false)
	during = func() {
		if _, err := s.drop(u, "id=?2", a); err != nil {
			t.Error(err)
		}
	}
	if err := s.write(context.Background(), u, m, "2026-05-04", true); err != changedMeanwhile {
		t.Error("used a deleted entry:", err)
	}
	if d, _ = s.summary(u, "2026-05-04", es); d.State != "own" || len(d.Lines) != 1 || d.Lines[0].Text != "My second version" {
		t.Errorf("the correction is lost: %+v", d)
	}
	during, body = func() {}, "no json"
	if err := s.write(context.Background(), u, m, "2026-05-04", true); err != unreadable {
		t.Error("unreadable answer:", err)
	}
	calls = 0
	if r, err := s.answer(context.Background(), u, "Where is the submarine?"); err != nil || r.Head != "Nothing written about that." || calls != 0 {
		t.Errorf("%+v %v, %d model calls", r, err, calls)
	}
}

func TestAnswers(t *testing.T) {
	s, _ := start(t)
	u := person(t, s, "Ada", "UTC", at("2026-05-13T12:00:00Z")) // a Wednesday
	put(t, s, u, "2026-05-04", "09:00", "Walked to the lighthouse with Mila.")
	put(t, s, u, "2026-05-06", "09:00", "Mila rang about the lighthouse keys.")
	put(t, s, u, "2025-06-01", "09:00", "Bought a red kettle.")
	put(t, s, u, "2026-05-12", "09:00", "東京でラーメンを食べた")
	if _, err := s.keepPerson(u, 0, "Mila", ""); err != nil {
		t.Fatal(err)
	}
	b := person(t, s, "Ben", "UTC", u.now)
	put(t, s, b, "2026-05-05", "09:00", "A submarine, only Ben knows.")
	for q, want := range map[string]string{
		"When did I last see Mila?":        "The last time in your journal was 6 May 2026, 7 days ago.",
		"walking to the lighthouse":        "1 entry about this.",
		"What happened last week?":         "2 entries from 4 May to 10 May 2026.",
		"What did I do on 4 May?":          "1 entry on 4 May 2026.",
		"What did I buy in June?":          "Nothing written about that in June 2025.",
		"kettle in June":                   "1 entry in June 2025.",
		"submarine":                        "Nothing written about that.",
		"Did I meet Mila yesterday?":       "Nothing written about that yesterday.",
		"ラーメン":                             "1 entry about this.",
		"how often lighthouse":             "2 entries on 2 days.",
		`"* OR kettle`:                     "1 entry about this.",
		"red submarine with a green whale": "Nothing written about that.",
		"?":                                "Name a person, a place, a word or a time, and I look it up.",
	} {
		r, err := s.answer(context.Background(), u, q)
		if err != nil {
			t.Errorf("%s: %v", q, err)
		} else if r.Head != want {
			t.Errorf("%s\n got %s\nwant %s", q, r.Head, want)
		}
	}
}

func TestSignature(t *testing.T) {
	now, body := time.Unix(1_800_000_000, 0), []byte("hello")
	good := fmt.Sprintf("t=%d,v1=%s", now.Unix(), signature("s", fmt.Sprint(now.Unix()), body))
	if !signedBy("s", good, body, now) {
		t.Error("refused a good signature")
	}
	if signedBy("x", good, body, now) || signedBy("s", good, []byte("hello!"), now) || signedBy("s", good, body, now.Add(6*time.Minute)) || signedBy("s", good, body, now.Add(-6*time.Minute)) || signedBy("s", "", body, now) || signedBy("s", "t=9223372036854775807,v1=", body, now) {
		t.Error("accepted a bad signature")
	}
}

func TestLock(t *testing.T) {
	s, _ := start(t)
	u := person(t, s, "Ada", "UTC", time.Unix(1_800_000_000, 0))
	u.set["lock"] = int64(20)
	if _, err := s.a.DB.Insert("sessions", Row{"token": platform.Hash("cookie"), "user_id": u.uid, "created_at": u.now.Unix(), "expires_at": u.now.Unix() + 1<<30}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/app", nil)
	r.AddCookie(&http.Cookie{Name: "sid", Value: "cookie"})
	c := &ctx{R: r}
	step := func(d time.Duration, want bool) {
		t.Helper()
		u.now = u.now.Add(d)
		if ok, err := s.open(u, c); err != nil || ok != want {
			t.Errorf("after %s: %v %v", d, ok, err)
		}
	}
	step(time.Minute, true)
	for range 5 {
		step(19*time.Minute, true) // each visit starts the time again
	}
	step(20*time.Minute, false)
	step(time.Second, false) // looking at the locked page does not open it
	u.set["lock"] = int64(0)
	step(time.Hour, true)
	c.R = httptest.NewRequest("GET", "/app", nil)
	u.set["lock"] = int64(20)
	step(0, false)
}

func TestNight(t *testing.T) {
	s, _ := start(t)
	now := at("2026-05-05T04:00:00Z")
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var q struct{ Messages []struct{ Content string } }
		_ = json.NewDecoder(r.Body).Decode(&q)
		var in struct{ Entries []struct{ ID int64 } }
		_ = json.Unmarshal([]byte(q.Messages[1].Content), &in)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": fmt.Sprintf(`{"lines":[{"text":"You rested.","entries":[%d]}]}`, in.Entries[0].ID)}}}})
	}))
	defer srv.Close()
	if _, err := s.a.DB.Run("UPDATE workspaces SET llm_base=?,llm_model='m' WHERE id=1", srv.URL); err != nil {
		t.Fatal(err)
	}
	a, b := person(t, s, "Ada", "UTC", now), person(t, s, "Ben", "UTC", now)
	for _, u := range []*self{a, b} {
		if _, err := s.a.DB.Run("INSERT INTO members(workspace_id,user_id,role,created_at) VALUES(1,?,'viewer',1)", u.uid); err != nil {
			t.Fatal(err)
		}
		put(t, s, u, "2026-05-04", "09:00", "Slept long.")
		put(t, s, u, "2026-05-04", "12:00", "Ate soup.")
	}
	if _, err := s.a.DB.Run("UPDATE journals SET helper=?,helper_ws=1,nightly=1,nudge='21:00',made='2026-05-03',nudged='2026-05-03' WHERE user_id=?", host(s.model(1)), a.uid); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		s.nightly(context.Background(), now)
		for range cap(s.desk) { // wait until all places are free again
			s.desk <- struct{}{}
		}
		for range cap(s.desk) {
			<-s.desk
		}
	}
	if calls != 1 || s.a.DB.Int("SELECT COUNT(*) FROM sentences WHERE user_id=?", a.uid) != 1 || s.a.DB.Int("SELECT COUNT(*) FROM sentences WHERE user_id=?", b.uid) != 0 {
		t.Errorf("%d calls; only the person who agreed gets one summary", calls)
	}
	notes := func() int64 { return s.a.DB.Int("SELECT COUNT(*) FROM notifications WHERE user_id=?", a.uid) }
	n := notes()
	s.nudge(at("2026-05-05T20:59:00Z"))
	if notes() != n {
		t.Error("reminded too early")
	}
	s.nudge(at("2026-05-05T21:00:10Z"))
	s.nudge(at("2026-05-05T21:00:40Z"))
	if notes() != n+1 {
		t.Errorf("reminded %d times", notes()-n)
	}
}
