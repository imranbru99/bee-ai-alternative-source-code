package app

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/bee-ai-alternative-source-code/internal/platform"
)

const maxText = 20000

// draft is an entry before it is stored.
type draft struct {
	Text, Place, Kind, Ref, Zone, Day string
	At                                time.Time
	Whole                             bool // no clock time
	Photo                             *picture
	Import                            int64
	Quiet                             bool // do not look for facts, people and to-dos
}

// add stores an entry and looks for suggestions in it. An entry with a known Ref is not stored twice.
func (s *service) add(u *self, d draft) (id int64, fresh bool, err error) {
	tx, err := s.a.DB.Begin()
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if id, fresh, err = s.addTx(tx, u, d); err != nil || !fresh {
		return id, false, err
	}
	return id, true, tx.Commit()
}

func (s *service) addTx(tx *sql.Tx, u *self, d draft) (int64, bool, error) {
	if d.Ref != "" {
		var id int64
		if err := tx.QueryRow("SELECT id FROM entries WHERE user_id=? AND ref=?", u.uid, d.Ref).Scan(&id); err == nil {
			return id, false, nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return 0, false, err
		}
	}
	if d.Zone == "" {
		d.Zone = u.loc.String()
	}
	if d.Kind == "" {
		d.Kind = "note"
	}
	id, err := txInsert(tx, "entries", Row{"user_id": u.uid, "day": d.Day, "at": d.At.Unix(), "zone": d.Zone, "whole": d.Whole, "kind": d.Kind, "text": d.Text, "place": d.Place, "ref": d.Ref, "import_id": d.Import, "created_at": platform.Now()})
	if err != nil {
		return 0, false, err
	}
	if d.Photo != nil {
		if _, err := txInsert(tx, "photos", Row{"user_id": u.uid, "entry_id": id, "w": d.Photo.w, "h": d.Photo.h, "data": d.Photo.data}); err != nil {
			return 0, false, err
		}
	}
	return id, true, s.notice(tx, u, id, d.Day, d.Text, d.Quiet)
}

// notice links known people and adds suggestions. A refused suggestion does not come back.
func (s *service) notice(tx *sql.Tx, u *self, id int64, day, text string, quiet bool) error {
	if !quiet {
		for _, n := range namesIn(text) {
			if _, err := tx.Exec("INSERT INTO people(user_id,name,mark,state,created_at) SELECT ?1,?2,?3,'new',?4 WHERE NOT EXISTS(SELECT 1 FROM refused WHERE user_id=?1 AND mark=?3) ON CONFLICT DO NOTHING", u.uid, n, mark("person", n), platform.Now()); err != nil {
				return err
			}
		}
	}
	rows, err := tx.Query("SELECT id,name FROM people WHERE user_id=?", u.uid)
	if err != nil {
		return err
	}
	ids := []int64{}
	for rows.Next() {
		var p int64
		var n string
		if err := rows.Scan(&p, &n); err != nil {
			_ = rows.Close()
			return err
		}
		if named(text, n) {
			ids = append(ids, p)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, p := range ids {
		if _, err := tx.Exec("INSERT INTO mentions(entry_id,person_id) VALUES(?,?) ON CONFLICT DO NOTHING", id, p); err != nil {
			return err
		}
	}
	if quiet {
		return nil
	}
	for _, f := range factsIn(text) {
		if err := suggest(tx, u.uid, id, "fact", f); err != nil {
			return err
		}
	}
	for _, f := range todosIn(text, day) {
		if err := suggest(tx, u.uid, id, "todo", f); err != nil {
			return err
		}
	}
	return nil
}

func suggest(tx *sql.Tx, uid, entry int64, kind string, f found) error {
	m := mark(kind, f.Text)
	if kind == "todo" { // the same task may come again after it was done
		if _, err := tx.Exec("DELETE FROM finds WHERE user_id=? AND kind='todo' AND mark=? AND state='done'", uid, m); err != nil {
			return err
		}
	}
	_, err := tx.Exec("INSERT INTO finds(user_id,kind,text,mark,entry_id,quote,due,created_at) SELECT ?1,?2,?3,?4,?5,?6,?7,?8 WHERE NOT EXISTS(SELECT 1 FROM refused WHERE user_id=?1 AND mark=?4) ON CONFLICT DO NOTHING",
		uid, kind, platform.Trunc(200, f.Text), m, entry, platform.Trunc(400, f.Quote), f.Due, platform.Now())
	return err
}

// afterDelete removes what was made from entries that are gone. It runs in the same transaction.
var afterDelete = []string{
	"DELETE FROM shares WHERE user_id=?1 AND NOT EXISTS(SELECT 1 FROM shared_entries x WHERE x.share_id=shares.id)",
	"DELETE FROM people WHERE user_id=?1 AND state='new' AND NOT EXISTS(SELECT 1 FROM mentions m WHERE m.person_id=people.id)",
	"DELETE FROM days WHERE user_id=?1 AND mood=0 AND NOT EXISTS(SELECT 1 FROM entries e WHERE e.user_id=days.user_id AND e.day=days.day)",
	"DELETE FROM sentences WHERE user_id=?1 AND NOT EXISTS(SELECT 1 FROM entries e WHERE e.user_id=sentences.user_id AND e.day=sentences.day)",
}

// drop deletes entries with everything that was made from them: pictures, search words,
// suggestions and facts, summary sentences and shares.
func (s *service) drop(u *self, where string, args ...any) (int64, error) {
	var n int64
	err := s.secure(func(tx *sql.Tx) error {
		var err error
		n, err = dropTx(tx, u, where, args...)
		return err
	})
	return n, err
}

// dropTx expects a condition that comes from code. Its first argument is ?2.
func dropTx(tx *sql.Tx, u *self, where string, args ...any) (int64, error) {
	args = append([]any{u.uid}, args...)
	pick := "SELECT id FROM entries WHERE user_id=?1 AND (" + where + ")"
	if _, err := tx.Exec("DELETE FROM sentences WHERE user_id=?1 AND id IN(SELECT sentence_id FROM sources WHERE entry_id IN("+pick+"))", args...); err != nil {
		return 0, err
	}
	res, err := tx.Exec("DELETE FROM entries WHERE id IN("+pick+")", args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, execAll(tx, afterDelete, u.uid)
}

// entries reads entries for display.
func (s *service) entries(u *self, where string, args ...any) ([]Row, error) {
	rs, err := s.a.DB.All("SELECT e.*,p.id AS photo,p.w,p.h FROM entries e LEFT JOIN photos p ON p.entry_id=e.id WHERE e.user_id=? AND "+where, append([]any{u.uid}, args...)...)
	for _, r := range rs {
		s.dress(u.loc, r)
	}
	return rs, err
}

func (s *service) dress(home *time.Location, r Row) {
	l := zone(r.S("zone"))
	r["Clock"], r["Away"] = "", ""
	if !r.B("whole") {
		t := time.Unix(r.I("at"), 0)
		r["Clock"] = t.In(l).Format("15:04")
		if _, a := t.In(l).Zone(); l.String() != home.String() {
			if _, b := t.In(home).Zone(); a != b {
				r["Away"] = city(l.String()) + " time"
			}
		}
	}
	r["Long"], r["Short"] = long(r.S("day")), short(r.S("day"))
	r["Month"] = monthOf(r.S("day"))
}

func monthOf(day string) string { return strings.TrimPrefix(say(day, "01"), "0") }

var dayRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func (s *service) dayRoutes() {
	s.a.Dashboard = func(c *ctx) (string, Row, error) {
		u, err := s.self(c.User, c.WSID())
		if err != nil {
			return "", nil, err
		}
		c.W.Header().Set("Cache-Control", "no-store")
		if open, err := s.open(u, c); err != nil {
			return "", nil, err
		} else if !open {
			return "locked", Row{"Title": "Locked", "Next": "/app"}, nil
		}
		d, err := s.dayPage(u, u.today())
		if err != nil {
			return "", nil, err
		}
		d["Lock"], d["Zone"], d["Today"] = u.set.I("lock"), u.loc.String(), u.today()
		d["Asks"] = 0
		return "day", d, nil
	}
	s.mine("GET /app/day/{day}", func(u *self, c *ctx) error {
		day := c.R.PathValue("day")
		if _, ok := parseDay(day); !ok || !dayRe.MatchString(day) {
			return platform.ErrNotFound
		}
		if day > shift(u.today(), 1) {
			return platform.UserError("That day has not come yet.")
		}
		d, err := s.dayPage(u, day)
		if err != nil {
			return err
		}
		return s.page(u, c, "day", d)
	})
	s.mine("GET /app/go", func(u *self, c *ctx) error { // the date field of the day page
		if _, ok := parseDay(c.F("day")); !ok {
			return c.Fail("/app", "Choose a day.")
		}
		return c.Go("/app/day/"+c.F("day"), "")
	})
	s.mine("POST /app/entries", func(u *self, c *ctx) error {
		d, err := s.form(u, c)
		if err != nil {
			return err
		}
		if d.Photo != nil {
			if err := s.a.Spend(u.ws, "pictures", 1); err != nil {
				return err
			}
		}
		id, _, err := s.add(u, d)
		if err != nil {
			if d.Photo != nil {
				s.a.Meter(u.ws, "pictures", -1)
			}
			return err
		}
		to := "/app"
		if d.Day != u.today() {
			to = "/app/day/" + d.Day
		}
		return c.Go(fmt.Sprintf("%s#e%d", to, id), "")
	})
	s.mine("GET /app/entries/{id}", func(u *self, c *ctx) error {
		rs, err := s.entries(u, "e.id=?", c.ID("id"))
		if err != nil {
			return err
		}
		if len(rs) == 0 {
			return platform.ErrNotFound
		}
		return s.page(u, c, "entry", Row{"Title": "Change an entry", "E": rs[0]})
	})
	s.mine("POST /app/entries/{id}", func(u *self, c *ctx) error {
		old, err := s.a.DB.One("SELECT e.*,(SELECT COUNT(*) FROM photos p WHERE p.entry_id=e.id) AS photo FROM entries e WHERE e.id=? AND e.user_id=?", c.ID("id"), u.uid)
		if err != nil {
			return err
		}
		if old == nil {
			return platform.ErrNotFound
		}
		return s.change(u, c, old)
	})
	s.mine("POST /app/entries/{id}/delete", func(u *self, c *ctx) error {
		e, err := s.a.DB.One("SELECT day FROM entries WHERE id=? AND user_id=?", c.ID("id"), u.uid)
		if err != nil {
			return err
		}
		if e == nil {
			return platform.ErrNotFound
		}
		if _, err := s.drop(u, "id=?2", c.ID("id")); err != nil {
			return err
		}
		return c.Go("/app/day/"+e.S("day"), "The entry is gone, with everything that was made from it.")
	})
	s.mine("POST /app/day/{day}/delete", func(u *self, c *ctx) error {
		day := c.R.PathValue("day")
		if _, ok := parseDay(day); !ok {
			return platform.ErrNotFound
		}
		if err := s.dropDay(u, day); err != nil {
			return err
		}
		return c.Go("/app/days?year="+day[:4], short(day)+" was deleted.")
	})
	s.mine("POST /app/day/{day}/mood", func(u *self, c *ctx) error {
		day := c.R.PathValue("day")
		if _, ok := parseDay(day); !ok || day > u.today() {
			return platform.ErrNotFound
		}
		n, _ := strconv.Atoi(c.F("mood"))
		if !u.set.B("mood") || n < 0 || n > 5 {
			return platform.UserError("Switch mood on under Privacy first, and choose one of the five.")
		}
		if _, err := s.a.DB.Run("INSERT INTO days(user_id,day,mood) VALUES(?,?,?) ON CONFLICT(user_id,day) DO UPDATE SET mood=excluded.mood", u.uid, day, n); err != nil {
			return err
		}
		return c.Go("/app/day/"+day, "")
	})
	s.mine("POST /app/zone", func(u *self, c *ctx) error {
		z := c.F("zone")
		if !goodZone(z) {
			return platform.UserError("This time zone is not known.")
		}
		if _, err := s.a.DB.Run("UPDATE users SET timezone=? WHERE id=?", z, u.uid); err != nil {
			return err
		}
		return c.Go("/app", "New entries use the time in "+city(z)+". Older entries keep the time they were written in.")
	})
	s.mine("GET /app/photo/{id}", func(u *self, c *ctx) error {
		return s.photo(c, "SELECT data FROM photos WHERE id=? AND user_id=?", c.ID("id"), u.uid)
	})
	s.summaryRoutes()
}

func (s *service) dropDay(u *self, day string) error {
	return s.secure(func(tx *sql.Tx) error {
		if _, err := dropTx(tx, u, "day=?2", day); err != nil {
			return err
		}
		return execAll(tx, []string{"DELETE FROM sentences WHERE user_id=?1 AND day=?2", "DELETE FROM days WHERE user_id=?1 AND day=?2", "DELETE FROM shares WHERE user_id=?1 AND day=?2", "DELETE FROM ticks WHERE user_id=?1 AND day=?2"}, u.uid, day)
	})
}

func (s *service) photo(c *ctx, q string, args ...any) error {
	r, err := s.a.DB.One(q, args...)
	if err != nil {
		return err
	}
	if r == nil {
		return platform.ErrNotFound
	}
	h := c.W.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Disposition", "inline; filename=\"picture.jpg\"")
	_, err = io.WriteString(c.W, r.S("data"))
	return err
}

// form reads the fields of an entry.
func (s *service) form(u *self, c *ctx) (draft, error) {
	d := draft{Kind: "note"}
	if err := c.R.ParseMultipartForm(8 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			return d, platform.UserError("The picture is larger than 6 MB. Choose a smaller one.")
		}
		return d, platform.UserError("The form could not be read.")
	}
	d.Text, d.Place = clean(c.R.FormValue("text"), maxText), flat(c.F("place"), 120)
	if c.F("spoken") == "1" {
		d.Kind = "spoken"
	}
	d.Day = c.F("day")
	if d.Day == "" {
		d.Day = u.today()
	}
	if err := s.when(u, &d, c.F("time"), u.loc); err != nil {
		return d, err
	}
	if f, _, err := c.R.FormFile("photo"); err == nil {
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, 6<<20))
		if err != nil {
			return d, err
		}
		if len(b) > 0 {
			if d.Photo, err = readPicture(b); err != nil {
				return d, err
			}
		}
	}
	if d.Text == "" && d.Photo == nil {
		return d, platform.UserError("Write something or add a picture first.")
	}
	return d, nil
}

// when sets the moment of an entry. Without a time, today means now and an earlier day has no clock time.
func (s *service) when(u *self, d *draft, clock string, loc *time.Location) error {
	if _, ok := parseDay(d.Day); !ok || !dayRe.MatchString(d.Day) {
		return platform.UserError("Choose a day.")
	}
	if d.Day > u.today() {
		return platform.UserError("That day has not come yet.")
	}
	if clock == "" {
		if d.Day == u.today() {
			d.At = u.now
			return nil
		}
		d.Whole = true
		clock = "12:00"
	}
	t, ok := moment(d.Day, clock, loc, u.turn())
	if !ok {
		return platform.UserError("Enter the time as 14:05.")
	}
	d.At = t
	return nil
}

// change edits an entry. Sentences that were taken from the old words go with them.
func (s *service) change(u *self, c *ctx, old Row) error {
	id := old.I("id")
	text, place := clean(c.R.FormValue("text"), maxText), flat(c.F("place"), 120)
	if text == "" && old.I("photo") == 0 {
		return platform.UserError("An entry needs words or a picture. To remove it, use Delete.")
	}
	loc := zone(old.S("zone"))
	d := draft{Day: c.F("day")}
	at, whole := old.I("at"), old.B("whole")
	if clock := c.F("time"); clock != "" || d.Day != old.S("day") || !whole {
		now := time.Unix(at, 0).In(loc).Format("15:04")
		if d.Day != old.S("day") || clock != now || whole { // an untouched time keeps its seconds and its zone
			if clock == "" {
				if _, ok := parseDay(d.Day); !ok || d.Day > u.today() {
					return platform.UserError("Choose a day up to today.")
				}
				t, _ := moment(d.Day, "12:00", loc, u.turn())
				at, whole = t.Unix(), true
			} else {
				if err := s.when(u, &d, clock, loc); err != nil {
					return err
				}
				at, whole = d.At.Unix(), false
			}
		}
	}
	err := s.secure(func(tx *sql.Tx) error {
		if err := execAll(tx, []string{
			"DELETE FROM sentences WHERE user_id=?2 AND own=0 AND id IN(SELECT sentence_id FROM sources WHERE entry_id=?1)",
			"DELETE FROM finds WHERE user_id=?2 AND entry_id=?1 AND state='new'",
			"DELETE FROM mentions WHERE entry_id=?1 AND ?2>0",
		}, id, u.uid); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE entries SET text=?,place=?,day=?,at=?,whole=?,version=version+1 WHERE id=? AND user_id=?", text, place, d.Day, at, whole, id, u.uid); err != nil {
			return err
		}
		if d.Day != old.S("day") { // a day that is shared or described never gets an entry by moving it
			if err := execAll(tx, []string{"DELETE FROM shared_entries WHERE entry_id=?1", "DELETE FROM sources WHERE entry_id=?1"}, id); err != nil {
				return err
			}
		}
		rows, err := tx.Query("SELECT id,quote FROM finds WHERE user_id=? AND entry_id=? AND quote<>''", u.uid, id)
		if err != nil {
			return err
		}
		gone := []int64{}
		for rows.Next() {
			var n int64
			var q string
			if err := rows.Scan(&n, &q); err != nil {
				_ = rows.Close()
				return err
			}
			if !strings.Contains(strings.ReplaceAll(text, "’", "'"), strings.TrimSuffix(q, "…")) {
				gone = append(gone, n)
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		for _, n := range gone {
			if _, err := tx.Exec("UPDATE finds SET quote='' WHERE id=?", n); err != nil {
				return err
			}
		}
		if err := s.notice(tx, u, id, d.Day, text, false); err != nil {
			return err
		}
		return execAll(tx, afterDelete, u.uid)
	})
	if err != nil {
		return err
	}
	return c.Go(fmt.Sprintf("/app/day/%s#e%d", d.Day, id), "Saved.")
}

// dayPage collects everything for one day.
func (s *service) dayPage(u *self, day string) (Row, error) {
	db, today := s.a.DB, u.today()
	es, err := s.entries(u, "e.day=? ORDER BY e.whole DESC,e.at,e.id", day)
	if err != nil {
		return nil, err
	}
	ps, err := db.All("SELECT m.entry_id,p.id,p.name FROM mentions m JOIN people p ON p.id=m.person_id JOIN entries e ON e.id=m.entry_id WHERE e.user_id=? AND e.day=? AND p.state='kept' ORDER BY p.name", u.uid, day)
	if err != nil {
		return nil, err
	}
	who := map[int64][]Row{}
	for _, p := range ps {
		who[p.I("entry_id")] = append(who[p.I("entry_id")], p)
	}
	care := false
	for _, e := range es {
		e["People"] = who[e.I("id")]
		care = care || inDanger(e.S("text"))
	}
	sum, err := s.summary(u, day, es)
	if err != nil {
		return nil, err
	}
	d := Row{"Title": long(day), "Day": day, "Entries": es, "Sum": sum, "IsToday": day == today, "Prev": shift(day, -1), "Next": shift(day, 1), "HasNext": day < today, "Number": say(day, "2"), "Weekday": say(day, "Monday"), "MonthName": say(day, "January"), "YearNo": day[:4], "Month": monthOf(day), "Week": monday(day), "MoodOn": u.set.B("mood"), "TurnHour": u.turn()}
	if u.set.B("mood") {
		d["Mood"] = db.Int("SELECT mood FROM days WHERE user_id=? AND day=?", u.uid, day)
	}
	if care {
		if d["Help"], err = db.All("SELECT * FROM helplines WHERE workspace_id=? ORDER BY id LIMIT 6", u.ws); err != nil {
			return nil, err
		}
		d["Care"] = true
	}
	if d["Finds"], err = db.All("SELECT f.*,e.day FROM finds f JOIN entries e ON e.id=f.entry_id WHERE f.user_id=? AND f.state='new' AND (e.day=? OR ?) ORDER BY f.id DESC LIMIT 5", u.uid, day, day == today); err != nil {
		return nil, err
	}
	if d["Names"], err = db.All("SELECT p.* FROM people p WHERE p.user_id=? AND p.state='new' AND EXISTS(SELECT 1 FROM mentions m JOIN entries e ON e.id=m.entry_id WHERE m.person_id=p.id AND (e.day=? OR ?)) ORDER BY p.id DESC LIMIT 4", u.uid, day, day == today); err != nil {
		return nil, err
	}
	if d["Habits"], err = s.habits(u, day); err != nil {
		return nil, err
	}
	if day == today {
		if d["Todos"], err = s.todos(u, "f.state='kept' AND (f.due='' OR f.due<='"+shift(today, 2)+"') ORDER BY f.due='',f.due,f.id LIMIT 6"); err != nil {
			return nil, err
		}
		if len(es) == 0 {
			qs, err := db.All("SELECT name FROM questions WHERE workspace_id=? AND status='active' ORDER BY id", u.ws)
			if err != nil {
				return nil, err
			}
			if len(qs) > 0 {
				d["Question"] = qs[between("2020-01-01", day)%len(qs)].S("name")
			}
		}
	}
	if d["Before"], err = s.before(u, day); err != nil {
		return nil, err
	}
	d["SharedN"] = db.Int("SELECT COUNT(*) FROM shares WHERE user_id=? AND day=? AND until>?", u.uid, day, platform.Now())
	clocks := map[int64]string{}
	for i, e := range es {
		if clocks[e.I("id")] = e.S("Clock"); e.S("Clock") == "" {
			clocks[e.I("id")] = fmt.Sprintf("entry %d", i+1)
		}
	}
	d["Clocks"] = clocks
	return d, nil
}

// before finds the same date in earlier years, or a month earlier.
func (s *service) before(u *self, day string) ([]Row, error) {
	out := []Row{}
	ds, err := s.a.DB.All("SELECT DISTINCT day FROM entries WHERE user_id=? AND substr(day,6)=? AND day<? ORDER BY day DESC LIMIT 5", u.uid, day[5:], day)
	if err != nil {
		return nil, err
	}
	y, _ := strconv.Atoi(day[:4])
	for _, r := range ds {
		b, _ := strconv.Atoi(r.S("day")[:4])
		l := fmt.Sprintf("%d years ago", y-b)
		if y-b == 1 {
			l = "A year ago"
		}
		out = append(out, Row{"day": r.S("day"), "Label": l})
	}
	if len(out) == 0 {
		t, _ := parseDay(day)
		if m := t.AddDate(0, -1, 0); m.Day() == t.Day() && s.a.DB.Int("SELECT COUNT(*) FROM entries WHERE user_id=? AND day=?", u.uid, m.Format(iso)) > 0 {
			out = append(out, Row{"day": m.Format(iso), "Label": "A month ago"})
		}
	}
	for _, r := range out {
		es, err := s.entries(u, "e.day=? ORDER BY e.whole DESC,e.at,e.id", r.S("day"))
		if err != nil {
			return nil, err
		}
		sum, err := s.summary(u, r.S("day"), es)
		if err != nil {
			return nil, err
		}
		r["Text"], r["Short"], r["Month"] = lead(sum, es), short(r.S("day")), monthOf(r.S("day"))
		if i := slices.IndexFunc(es, func(e Row) bool { return e.I("photo") > 0 }); i >= 0 {
			r["Photo"] = es[i].I("photo")
		}
	}
	return out, nil
}

// back returns to the page a form was sent from.
func back(c *ctx, other string) string {
	if p, err := url.Parse(c.R.Referer()); err == nil && p.Host == c.R.Host && strings.HasPrefix(p.Path, "/app") && !strings.HasPrefix(p.Path, "/app/locked") {
		return p.Path
	}
	return other
}
