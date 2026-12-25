package app

import (
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/imranbru99/bee-ai-alternative-source-code/internal/platform"
)

// live is the condition for a share that still counts. Both people must still belong to the workspace.
const live = ` s.until>? AND EXISTS(SELECT 1 FROM users u WHERE u.id=s.user_id AND u.status='active') AND EXISTS(SELECT 1 FROM members m WHERE m.workspace_id=s.workspace_id AND m.user_id=s.user_id) `

func (s *service) shareRoutes() {
	db := s.a.DB
	s.mine("GET /app/shared", func(u *self, c *ctx) error {
		mine, err := db.All("SELECT s.*,t.name AS reader,(SELECT COUNT(*) FROM shared_entries x WHERE x.share_id=s.id) AS n FROM shares s LEFT JOIN users t ON t.id=s.to_user WHERE s.user_id=? AND s.until>? ORDER BY s.id DESC", u.uid, platform.Now())
		if err != nil {
			return err
		}
		for _, r := range mine {
			r["Short"], r["Until"] = short(r.S("day")), short(dayOf(time.Unix(r.I("until")-1, 0), u.loc, 0))
			if r.S("token") != "" {
				r["Link"] = s.a.Cfg.BaseURL + "/d/" + s.a.Open(r.S("token"))
			}
		}
		got, err := db.All("SELECT s.id,s.day,s.until,o.name AS writer FROM shares s JOIN users o ON o.id=s.user_id WHERE s.to_user=? AND s.workspace_id=? AND"+live+"ORDER BY s.id DESC", u.uid, u.ws, platform.Now())
		if err != nil {
			return err
		}
		for _, r := range got {
			r["Short"], r["Until"] = short(r.S("day")), short(dayOf(time.Unix(r.I("until")-1, 0), u.loc, 0))
		}
		return s.page(u, c, "shared", Row{"Title": "Shared days", "Mine": mine, "Got": got})
	})
	s.mine("GET /app/day/{day}/share", func(u *self, c *ctx) error {
		day := c.R.PathValue("day")
		es, err := s.entries(u, "e.day=? ORDER BY e.whole DESC,e.at,e.id", day)
		if err != nil {
			return err
		}
		if len(es) == 0 {
			return platform.ErrNotFound
		}
		sum, err := s.summary(u, day, es)
		if err != nil {
			return err
		}
		team, err := db.All("SELECT u.id,u.name FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? AND u.id<>? AND u.status='active' ORDER BY u.name", u.ws, u.uid)
		if err != nil {
			return err
		}
		return s.page(u, c, "share", Row{"Title": "Share " + short(day), "Day": day, "Entries": es, "Sum": sum, "Team": team, "Until": shift(u.today(), 7), "Max": shift(u.today(), 365), "Month": monthOf(day)})
	})
	s.mine("POST /app/day/{day}/share", func(u *self, c *ctx) error {
		day := c.R.PathValue("day")
		if err := c.R.ParseForm(); err != nil {
			return platform.UserError("The form could not be read.")
		}
		until := c.F("until")
		if _, ok := parseDay(until); !ok || until < u.today() || until > shift(u.today(), 366) {
			return platform.UserError("Choose an end date within a year.")
		}
		end, _ := moment(shift(until, 1), "00:00", u.loc, 0) // the last day counts in full
		to := Row{"n": c.F("to")}.I("n")
		if c.F("to") != "link" && db.Int("SELECT COUNT(*) FROM members m JOIN users x ON x.id=m.user_id WHERE m.workspace_id=? AND m.user_id=? AND m.user_id<>? AND x.status='active'", u.ws, to, u.uid) == 0 {
			return platform.UserError("Choose a colleague or a link.")
		}
		ids := []int64{}
		for _, v := range c.R.PostForm["entry"] {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && !slices.Contains(ids, n) {
				ids = append(ids, n)
			}
		}
		r := Row{"user_id": u.uid, "workspace_id": u.ws, "day": day, "summary": c.F("summary") == "1", "until": end.Unix(), "created_at": platform.Now()}
		if c.F("to") == "link" {
			t := platform.Token(20)
			r["token"], r["hash"] = s.a.Seal(t), platform.Hash(t)
		} else {
			r["to_user"] = to
		}
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		id, err := txInsert(tx, "shares", r)
		if err != nil {
			return err
		}
		n := int64(0)
		for _, e := range ids[:min(200, len(ids))] {
			res, err := tx.Exec("INSERT INTO shared_entries(share_id,entry_id) SELECT ?,id FROM entries WHERE id=? AND user_id=? AND day=?", id, e, u.uid, day)
			if err != nil {
				return err
			}
			k, _ := res.RowsAffected()
			n += k
		}
		if n == 0 {
			return platform.UserError("Choose at least one entry of this day.")
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		if to > 0 {
			s.a.Notify(to, u.name+" shared a day with you", fmt.Sprintf("/app/shared/%d", id))
		}
		return c.Go("/app/shared", "Shared. You can end it here at any time.")
	})
	s.mine("POST /app/shared/{id}/end", func(u *self, c *ctx) error {
		n := int64(0)
		if err := s.secure(func(tx *sql.Tx) error {
			res, err := tx.Exec("DELETE FROM shares WHERE id=? AND user_id=?", c.ID("id"), u.uid)
			if err == nil {
				n, err = res.RowsAffected()
			}
			return err
		}); err != nil {
			return err
		}
		if n == 0 {
			return platform.ErrNotFound
		}
		return c.Go("/app/shared", "Ended. Nobody can open it any more.")
	})
	// what a colleague received does not need the colleague's own journal to be unlocked
	s.a.Member("GET /app/shared/{id}", "viewer", func(c *ctx) error {
		sh, err := db.One("SELECT s.* FROM shares s WHERE s.id=? AND s.to_user=? AND s.workspace_id=? AND"+live, c.ID("id"), c.UID(), c.WSID(), platform.Now())
		return s.shared(c, sh, err, fmt.Sprintf("/app/shared/%d/photo/", c.ID("id")), "received")
	})
	s.a.Member("GET /app/shared/{id}/photo/{photo}", "viewer", func(c *ctx) error {
		return s.photo(c, "SELECT p.data FROM photos p JOIN shared_entries x ON x.entry_id=p.entry_id JOIN shares s ON s.id=x.share_id WHERE p.id=? AND s.id=? AND s.to_user=? AND s.workspace_id=? AND"+live, c.ID("photo"), c.ID("id"), c.UID(), c.WSID(), platform.Now())
	})
	byLink := func(c *ctx) (string, error) {
		c.W.Header().Set("Referrer-Policy", "no-referrer")
		c.W.Header().Set("X-Robots-Tag", "noindex, nofollow")
		if !s.a.Allow("link:"+c.IP(), 240, time.Minute) {
			return "", platform.UserError("Too many requests. Wait a minute.")
		}
		return platform.Hash(c.R.PathValue("token")), nil
	}
	s.a.Public("GET /d/{token}", func(c *ctx) error {
		h, err := byLink(c)
		if err != nil {
			return err
		}
		sh, err := db.One("SELECT s.* FROM shares s WHERE s.hash=? AND s.to_user IS NULL AND"+live, h, platform.Now())
		return s.shared(c, sh, err, "/d/"+c.R.PathValue("token")+"/photo/", "linked")
	})
	s.a.Public("GET /d/{token}/photo/{photo}", func(c *ctx) error {
		h, err := byLink(c)
		if err != nil {
			return err
		}
		return s.photo(c, "SELECT p.data FROM photos p JOIN shared_entries x ON x.entry_id=p.entry_id JOIN shares s ON s.id=x.share_id WHERE p.id=? AND s.hash=? AND s.to_user IS NULL AND"+live, c.ID("photo"), h, platform.Now())
	})
}

// shared shows the chosen entries of a day. The summary only has sentences whose sources are all shared.
func (s *service) shared(c *ctx, sh Row, err error, photos, page string) error {
	c.W.Header().Set("Cache-Control", "no-store")
	if err != nil {
		return err
	}
	if sh == nil {
		return platform.ErrNotFound
	}
	o, err := s.a.DB.One("SELECT id,name,timezone FROM users WHERE id=?", sh.I("user_id"))
	if err != nil {
		return err
	}
	u := &self{uid: o.I("id"), loc: zone(o.S("timezone")), now: time.Now(), set: Row{}}
	all, err := s.entries(u, "e.day=? ORDER BY e.whole DESC,e.at,e.id", sh.S("day"))
	if err != nil {
		return err
	}
	xs, err := s.a.DB.All("SELECT entry_id FROM shared_entries WHERE share_id=?", sh.I("id"))
	if err != nil {
		return err
	}
	in := map[int64]bool{}
	for _, x := range xs {
		in[x.I("entry_id")] = true
	}
	es := slices.DeleteFunc(slices.Clone(all), func(e Row) bool { return !in[e.I("id")] })
	ls := []line{}
	if sh.B("summary") {
		d, err := s.summary(u, sh.S("day"), all)
		if err != nil {
			return err
		}
		for _, l := range d.Lines {
			if len(l.From) > 0 && !slices.ContainsFunc(l.From, func(n int64) bool { return !in[n] }) {
				ls = append(ls, l)
			}
		}
	}
	day := sh.S("day")
	return c.Render(page, Row{"Title": short(day), "Day": day, "Entries": es, "Lines": ls, "Writer": o.S("name"), "Photos": photos, "Until": short(dayOf(time.Unix(sh.I("until")-1, 0), u.loc, 0)), "Number": say(day, "2"), "Weekday": say(day, "Monday"), "MonthName": say(day, "January"), "YearNo": day[:4], "Month": monthOf(day)})
}
