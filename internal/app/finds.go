package app

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/bee-ai-alternative-source-code/internal/platform"
)

func (s *service) todos(u *self, rest string) ([]Row, error) {
	rs, err := s.a.DB.All("SELECT f.*,e.day FROM finds f LEFT JOIN entries e ON e.id=f.entry_id WHERE f.user_id=? AND f.kind='todo' AND "+rest, u.uid)
	for _, r := range rs {
		if d := r.S("due"); d != "" {
			r["Due"], r["Late"] = near(d, u.today()), d < u.today()
		}
	}
	return rs, err
}

func (s *service) findRoutes() {
	s.mine("GET /app/facts", func(u *self, c *ctx) error {
		rs, err := s.a.DB.All("SELECT f.*,e.day FROM finds f LEFT JOIN entries e ON e.id=f.entry_id WHERE f.user_id=? AND f.kind='fact' ORDER BY f.id DESC", u.uid)
		if err != nil {
			return err
		}
		return s.page(u, c, "facts", Row{"Title": "About me", "New": only(rs, "new"), "Kept": only(rs, "kept"), "Refused": s.a.DB.Int("SELECT COUNT(*) FROM refused WHERE user_id=?", u.uid)})
	})
	s.mine("GET /app/todos", func(u *self, c *ctx) error {
		rs, err := s.todos(u, "1=1 ORDER BY f.due='',f.due,f.id DESC LIMIT 500")
		if err != nil {
			return err
		}
		return s.page(u, c, "todos", Row{"Title": "To-dos", "New": only(rs, "new"), "Open": only(rs, "kept"), "Done": only(rs, "done")})
	})
	s.mine("POST /app/finds", func(u *self, c *ctx) error { // written by hand
		kind, text, due := c.F("kind"), flat(c.F("text"), 200), c.F("due")
		if kind != "fact" && kind != "todo" || text == "" {
			return platform.UserError("Write a few words first.")
		}
		if _, ok := parseDay(due); due != "" && (!ok || kind != "todo") {
			return platform.UserError("Choose a date.")
		}
		m := mark(kind, text)
		if _, err := s.a.DB.Run("DELETE FROM refused WHERE user_id=? AND mark=?", u.uid, m); err != nil {
			return err
		}
		if _, err := s.a.DB.Run("INSERT INTO finds(user_id,kind,text,mark,state,due,created_at) VALUES(?,?,?,?,'kept',?,?) ON CONFLICT(user_id,kind,mark) DO UPDATE SET state='kept',text=excluded.text,due=excluded.due", u.uid, kind, text, m, due, platform.Now()); err != nil {
			return err
		}
		return c.Go("/app/"+kind+"s", "Kept.")
	})
	s.mine("POST /app/finds/{id}/{do}", func(u *self, c *ctx) error {
		f, err := s.a.DB.One("SELECT * FROM finds WHERE id=? AND user_id=?", c.ID("id"), u.uid)
		if err != nil {
			return err
		}
		if f == nil {
			return platform.ErrNotFound
		}
		to := back(c, "/app/"+f.S("kind")+"s")
		switch c.R.PathValue("do") {
		case "keep":
			text := flat(c.F("text"), 200)
			if text == "" {
				text = f.S("text")
			}
			due := f.S("due")
			if c.R.PostForm.Has("due") {
				if due = c.F("due"); due != "" {
					if _, ok := parseDay(due); !ok {
						return platform.UserError("Choose a date.")
					}
				}
			}
			m := mark(f.S("kind"), text)
			if n := s.a.DB.Int("SELECT COUNT(*) FROM finds WHERE user_id=? AND kind=? AND mark=? AND id<>?", u.uid, f.S("kind"), m, f.I("id")); n > 0 {
				return platform.UserError("You already have this one.")
			}
			// the first wording is remembered as answered, so that it is not suggested again
			if err := s.secure(func(tx *sql.Tx) error {
				if m != f.S("mark") {
					if _, err := tx.Exec("INSERT INTO refused(user_id,mark) VALUES(?,?) ON CONFLICT DO NOTHING", u.uid, f.S("mark")); err != nil {
						return err
					}
				}
				_, err := tx.Exec("UPDATE finds SET state='kept',text=?,mark=?,due=? WHERE id=?", text, m, due, f.I("id"))
				return err
			}); err != nil {
				return err
			}
			return c.Go(to, "Kept.")
		case "refuse":
			if err := s.secure(func(tx *sql.Tx) error {
				if _, err := tx.Exec("INSERT INTO refused(user_id,mark) VALUES(?,?) ON CONFLICT DO NOTHING", u.uid, f.S("mark")); err != nil {
					return err
				}
				_, err := tx.Exec("DELETE FROM finds WHERE id=?", f.I("id"))
				return err
			}); err != nil {
				return err
			}
			return c.Go(to, "Gone. It will not be suggested again.")
		case "done", "open":
			if f.S("kind") != "todo" || f.S("state") == "new" {
				return platform.ErrNotFound
			}
			st, day := "done", u.today()
			if c.R.PathValue("do") == "open" {
				st, day = "kept", ""
			}
			if _, err := s.a.DB.Run("UPDATE finds SET state=?,done_day=? WHERE id=?", st, day, f.I("id")); err != nil {
				return err
			}
			return c.Go(to, "")
		}
		return platform.ErrNotFound
	})
	s.mine("GET /app/people", func(u *self, c *ctx) error {
		rs, err := s.people(u)
		if err != nil {
			return err
		}
		return s.page(u, c, "people", Row{"Title": "People", "New": only(rs, "new"), "Kept": only(rs, "kept")})
	})
	s.mine("POST /app/people", func(u *self, c *ctx) error {
		id, err := s.keepPerson(u, 0, flat(c.F("name"), 60), flat(c.F("note"), 300))
		if err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/people/%d", id), "Saved. Earlier entries with this name are linked.")
	})
	one := func(u *self, c *ctx) (Row, error) {
		p, err := s.a.DB.One("SELECT * FROM people WHERE id=? AND user_id=?", c.ID("id"), u.uid)
		if err == nil && p == nil {
			err = platform.ErrNotFound
		}
		return p, err
	}
	s.mine("GET /app/people/{id}", func(u *self, c *ctx) error {
		p, err := one(u, c)
		if err != nil {
			return err
		}
		es, err := s.entries(u, "e.id IN(SELECT entry_id FROM mentions WHERE person_id=?) ORDER BY e.day DESC,e.at DESC LIMIT 100", p.I("id"))
		if err != nil {
			return err
		}
		n := s.a.DB.Int("SELECT COUNT(*) FROM mentions WHERE person_id=?", p.I("id"))
		bars := []platform.Point{}
		m, _ := parseDay(u.today()[:7] + "-01")
		for i := 11; i >= 0; i-- {
			t := m.AddDate(0, -i, 0)
			bars = append(bars, platform.Point{Label: t.Format("Jan"), N: s.a.DB.Int("SELECT COUNT(DISTINCT e.day) FROM mentions m JOIN entries e ON e.id=m.entry_id WHERE m.person_id=? AND e.user_id=? AND substr(e.day,1,7)=?", p.I("id"), u.uid, t.Format("2006-01"))})
		}
		return s.page(u, c, "person", Row{"Title": p.S("name"), "P": p, "Entries": es, "N": n, "Months": bars})
	})
	s.mine("POST /app/people/{id}", func(u *self, c *ctx) error {
		p, err := one(u, c)
		if err != nil {
			return err
		}
		name := flat(c.F("name"), 60)
		if name == "" {
			name = p.S("name")
		}
		note := p.S("note")
		if c.R.PostForm.Has("note") {
			note = flat(c.F("note"), 300)
		}
		if _, err := s.keepPerson(u, p.I("id"), name, note); err != nil {
			return err
		}
		return c.Go(back(c, "/app/people"), "Saved.")
	})
	s.mine("POST /app/people/{id}/{do}", func(u *self, c *ctx) error {
		p, err := one(u, c)
		if err != nil {
			return err
		}
		do := c.R.PathValue("do")
		if do != "forget" && do != "erase" {
			return platform.ErrNotFound
		}
		n, err := s.forget(u, p, do == "erase")
		if err != nil {
			return err
		}
		msg := p.S("name") + " is no longer in your list, and will not be suggested again. The entries stay."
		if do == "erase" {
			msg = fmt.Sprintf("%s and %s with this name were deleted.", p.S("name"), count(n, "entry", "entries"))
		}
		to := "/app/people"
		if p.S("state") == "new" {
			to = back(c, to)
		}
		return c.Go(to, msg)
	})
}

func only(rs []Row, state string) []Row {
	return slices.DeleteFunc(slices.Clone(rs), func(r Row) bool { return r.S("state") != state })
}

func count(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func (s *service) people(u *self) ([]Row, error) {
	rs, err := s.a.DB.All("SELECT p.*,COUNT(DISTINCT e.day) AS n,MAX(e.day) AS last,MIN(e.day) AS since FROM people p LEFT JOIN mentions m ON m.person_id=p.id LEFT JOIN entries e ON e.id=m.entry_id WHERE p.user_id=? GROUP BY p.id ORDER BY last DESC,p.name", u.uid)
	for _, r := range rs {
		if d := r.S("last"); d != "" {
			r["Last"] = near(d, u.today())
		}
	}
	return rs, err
}

// keepPerson saves a person and links every entry with the name.
func (s *service) keepPerson(u *self, id int64, name, note string) (int64, error) {
	name = strings.TrimPrefix(name, "@")
	if len([]rune(name)) < 2 {
		return 0, platform.UserError("Enter a name.")
	}
	m := mark("person", name)
	if s.a.DB.Int("SELECT COUNT(*) FROM people WHERE user_id=? AND mark=? AND id<>? AND (state='kept' OR ?>0)", u.uid, m, id, id) > 0 {
		return 0, platform.UserError("This person is already in your list.")
	}
	es, err := s.a.DB.All("SELECT id,text FROM entries WHERE user_id=?", u.uid)
	if err != nil {
		return 0, err
	}
	tx, err := s.a.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if id == 0 {
		if err := tx.QueryRow("INSERT INTO people(user_id,name,mark,note,state,created_at) VALUES(?,?,?,?,'kept',?) ON CONFLICT(user_id,mark) DO UPDATE SET state='kept',note=excluded.note,name=excluded.name RETURNING id", u.uid, name, m, note, platform.Now()).Scan(&id); err != nil {
			return 0, err
		}
	} else if _, err := tx.Exec("UPDATE people SET name=?,mark=?,note=?,state='kept' WHERE id=? AND user_id=?", name, m, note, id, u.uid); err != nil {
		return 0, err
	}
	if err := execAll(tx, []string{"DELETE FROM mentions WHERE person_id=?1", "DELETE FROM refused WHERE user_id=?2 AND mark=?3 AND ?1>0"}, id, u.uid, m); err != nil {
		return 0, err
	}
	for _, e := range es {
		if named(e.S("text"), name) {
			if _, err := tx.Exec("INSERT INTO mentions(entry_id,person_id) SELECT id,? FROM entries WHERE id=? ON CONFLICT DO NOTHING", id, e.I("id")); err != nil {
				return 0, err
			}
		}
	}
	return id, tx.Commit()
}

// forget removes a person. With erase, every entry, fact, to-do and summary sentence with the name goes too.
func (s *service) forget(u *self, p Row, erase bool) (int64, error) {
	var n int64
	name := p.S("name")
	err := s.secure(func(tx *sql.Tx) error {
		if erase {
			for _, t := range []string{"entries", "finds", "sentences"} {
				ids, err := naming(tx, "SELECT id,text FROM "+t+" WHERE user_id=?", u.uid, name)
				if err != nil {
					return err
				}
				for _, id := range ids {
					if t == "entries" {
						k, err := dropTx(tx, u, "id=?2", id)
						if err != nil {
							return err
						}
						n += k
					} else if _, err := tx.Exec("DELETE FROM "+t+" WHERE id=?", id); err != nil {
						return err
					}
				}
			}
			// places are written by hand and may hold a name as well
			ids, err := naming(tx, "SELECT id,place FROM entries WHERE user_id=?", u.uid, name)
			if err != nil {
				return err
			}
			for _, id := range ids {
				k, err := dropTx(tx, u, "id=?2", id)
				if err != nil {
					return err
				}
				n += k
			}
		} else if _, err := tx.Exec("INSERT INTO refused(user_id,mark) VALUES(?,?) ON CONFLICT DO NOTHING", u.uid, p.S("mark")); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM people WHERE id=? AND user_id=?", p.I("id"), u.uid)
		return err
	})
	return n, err
}

func naming(tx *sql.Tx, q string, uid int64, name string) ([]int64, error) {
	rows, err := tx.Query(q, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		var t string
		if err := rows.Scan(&id, &t); err != nil {
			return nil, err
		}
		if named(t, name) {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

// habits lists habits with the four weeks up to day. There are no streaks: a missed day is only a gap.
func (s *service) habits(u *self, day string) ([]Row, error) {
	rs, err := s.a.DB.All("SELECT * FROM habits WHERE user_id=? AND resting=0 ORDER BY id", u.uid)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		if err := s.dots(u, r, day); err != nil {
			return nil, err
		}
	}
	return rs, nil
}

func (s *service) dots(u *self, r Row, day string) error {
	ts, err := s.a.DB.All("SELECT day FROM ticks WHERE habit_id=? AND day BETWEEN ? AND ?", r.I("id"), shift(day, -27), day)
	if err != nil {
		return err
	}
	on := map[string]bool{}
	for _, t := range ts {
		on[t.S("day")] = true
	}
	dots := []Row{}
	for i := 27; i >= 0; i-- {
		d := shift(day, -i)
		dots = append(dots, Row{"day": d, "On": on[d], "Name": say(d, "Monday 2 January")})
	}
	r["Dots"], r["N"], r["Done"] = dots, len(ts), on[day]
	return nil
}

func (s *service) habitRoutes() {
	s.mine("GET /app/habits", func(u *self, c *ctx) error {
		rs, err := s.a.DB.All("SELECT * FROM habits WHERE user_id=? ORDER BY resting,id", u.uid)
		if err != nil {
			return err
		}
		for _, r := range rs {
			if err := s.dots(u, r, u.today()); err != nil {
				return err
			}
		}
		return s.page(u, c, "habits", Row{"Title": "Habits", "Habits": rs})
	})
	s.mine("POST /app/habits", func(u *self, c *ctx) error {
		name := flat(c.F("name"), 60)
		if name == "" {
			return platform.UserError("Name the habit.")
		}
		if s.a.DB.Int("SELECT COUNT(*) FROM habits WHERE user_id=?", u.uid) >= 30 {
			return platform.UserError("Thirty habits are enough. Delete one first.")
		}
		if _, err := s.a.DB.Insert("habits", Row{"user_id": u.uid, "name": name, "why": flat(c.F("why"), 200), "created_at": platform.Now()}); err != nil {
			return err
		}
		return c.Go("/app/habits", "Added.")
	})
	s.mine("POST /app/habits/{id}/{do}", func(u *self, c *ctx) error {
		h, err := s.a.DB.One("SELECT * FROM habits WHERE id=? AND user_id=?", c.ID("id"), u.uid)
		if err != nil {
			return err
		}
		if h == nil {
			return platform.ErrNotFound
		}
		to := back(c, "/app/habits")
		switch c.R.PathValue("do") {
		case "tick":
			day := c.F("day")
			if _, ok := parseDay(day); !ok || day > u.today() {
				return platform.UserError("Choose a day up to today.")
			}
			n, err := s.a.DB.Changed("DELETE FROM ticks WHERE habit_id=? AND day=?", h.I("id"), day)
			if err == nil && n == 0 {
				_, err = s.a.DB.Run("INSERT INTO ticks(habit_id,user_id,day) VALUES(?,?,?) ON CONFLICT DO NOTHING", h.I("id"), u.uid, day)
			}
			if err != nil {
				return err
			}
			return c.Go(to, "")
		case "rest":
			if _, err := s.a.DB.Run("UPDATE habits SET resting=1-resting WHERE id=?", h.I("id")); err != nil {
				return err
			}
			return c.Go(to, "")
		case "delete":
			if err := s.secure(func(tx *sql.Tx) error { _, err := tx.Exec("DELETE FROM habits WHERE id=?", h.I("id")); return err }); err != nil {
				return err
			}
			return c.Go("/app/habits", "Deleted with all its days.")
		}
		return platform.ErrNotFound
	})
}

// nudge reminds a person to write, once a day, and only when the page is still empty.
func (s *service) nudge(now time.Time) {
	rs, err := s.a.DB.All("SELECT u.id,u.timezone,j.nudge,j.nudged,j.turn FROM journals j JOIN users u ON u.id=j.user_id WHERE j.nudge<>'' AND u.status='active'")
	if err != nil {
		return
	}
	for _, r := range rs {
		loc, turn := zone(r.S("timezone")), int(r.I("turn"))
		day := dayOf(now, loc, turn)
		at, ok := moment(day, r.S("nudge"), loc, turn)
		if !ok || now.Before(at) || now.Sub(at) > 2*time.Hour || r.S("nudged") >= day {
			continue
		}
		if n, err := s.a.DB.Changed("UPDATE journals SET nudged=? WHERE user_id=? AND nudged<?", day, r.I("id"), day); err != nil || n == 0 {
			continue
		}
		if s.a.DB.Int("SELECT COUNT(*) FROM entries WHERE user_id=? AND day=? AND kind<>'event'", r.I("id"), day) == 0 {
			s.a.Notify(r.I("id"), "Your page of today is still empty. A line is enough.", "/app")
		}
	}
}

// tidy removes what has ended: shares, half-finished uploads and old locks.
func (s *service) tidy(now time.Time) {
	if s.a.DB.Int("SELECT (SELECT COUNT(*) FROM shares WHERE until<?1)+(SELECT COUNT(*) FROM parcels WHERE created_at<?2)", now.Unix(), now.Add(-24*time.Hour).Unix()) == 0 {
		return
	}
	_ = s.secure(func(tx *sql.Tx) error {
		return execAll(tx, []string{"DELETE FROM shares WHERE until<?1", "DELETE FROM parcels WHERE created_at<?1-86400"}, now.Unix())
	})
}
