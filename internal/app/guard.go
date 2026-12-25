package app

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/bee-ai-alternative-source-code/internal/agent"
	"github.com/imranbru99/bee-ai-alternative-source-code/internal/platform"
)

// session names the current sign-in the way the platform stores it.
func session(c *ctx) string {
	ck, err := c.R.Cookie("sid")
	if err != nil {
		return ""
	}
	return platform.Hash(ck.Value)
}

// open reports whether the journal is unlocked on this device, and counts the visit as activity.
func (s *service) open(u *self, c *ctx) (bool, error) {
	wait := u.set.I("lock") * 60
	if wait == 0 {
		return true, nil
	}
	id, now := session(c), u.now.Unix()
	r, err := s.a.DB.One("SELECT s.created_at,(SELECT last FROM unlocks k WHERE k.session=s.token) AS last FROM sessions s WHERE s.token=?", id)
	if err != nil || r == nil {
		return false, err
	}
	last := r.I("created_at") // signing in needs the password as well
	if r["last"] != nil {
		last = r.I("last")
	}
	if now-last >= wait {
		return false, nil
	}
	if r["last"] == nil || now-last >= 15 {
		_, err = s.a.DB.Run("INSERT INTO unlocks(session,last) VALUES(?1,?2) ON CONFLICT(session) DO UPDATE SET last=excluded.last WHERE unlocks.last>0", id, now)
	}
	return true, err
}

func (s *service) lockRoutes() {
	next := func(v string) string {
		if !strings.HasPrefix(v, "/app") || strings.ContainsAny(v, "\\\r\n") || strings.HasPrefix(v, "/app/locked") || strings.HasPrefix(v, "/app/photo") {
			return "/app"
		}
		return v
	}
	s.a.Member("GET /app/locked", "viewer", func(c *ctx) error {
		c.W.Header().Set("Cache-Control", "no-store")
		return c.Render("locked", Row{"Title": "Locked", "Next": next(c.F("next"))})
	})
	s.a.Member("POST /app/lock", "viewer", func(c *ctx) error {
		if _, err := s.a.DB.Run("INSERT INTO unlocks(session,last) VALUES(?,0) ON CONFLICT(session) DO UPDATE SET last=0", session(c)); err != nil {
			return err
		}
		return c.Go("/app/locked", "")
	})
	s.a.Member("POST /app/unlock", "viewer", func(c *ctx) error {
		quiet := c.R.Header.Get("X-Quiet") != ""
		if !s.a.Allow(fmt.Sprintf("unlock:%d", c.UID()), 8, 10*time.Minute) {
			if quiet {
				return c.JSON(429, Row{"error": "Too many tries. Wait ten minutes."})
			}
			return c.Fail("/app/locked", "Too many tries. Wait ten minutes.")
		}
		if !platform.CheckPassword(c.User.S("pass"), c.R.FormValue("password")) {
			if quiet {
				return c.JSON(403, Row{"error": "The password is not right."})
			}
			return c.Fail("/app/locked", "The password is not right.")
		}
		if _, err := s.a.DB.Run("INSERT INTO unlocks(session,last) VALUES(?,?) ON CONFLICT(session) DO UPDATE SET last=excluded.last", session(c), platform.Now()); err != nil {
			return err
		}
		if quiet {
			return c.JSON(200, Row{"ok": true})
		}
		return c.Go(next(c.F("next")), "")
	})
	// somebody who is typing counts as present
	s.mine("POST /app/awake", func(_ *self, c *ctx) error { c.W.WriteHeader(http.StatusNoContent); return nil })
}

func (s *service) settingRoutes() {
	s.mine("GET /app/privacy", func(u *self, c *ctx) error {
		m := s.model(u.ws)
		_, on := s.helper(u)
		return s.page(u, c, "privacyset", Row{"Title": "Privacy", "J": u.set, "Host": host(m), "Ready": m.Ready(), "On": on, "Stale": u.set.S("helper") != "" && !on, "Was": u.set.S("helper"), "Turns": []int{0, 1, 2, 3, 4, 5, 6}, "Locks": []int{0, 5, 10, 20, 60, 240}, "Moods": s.a.DB.Int("SELECT COUNT(*) FROM days WHERE user_id=? AND mood>0", u.uid)})
	})
	s.mine("POST /app/privacy", func(u *self, c *ctx) error {
		turn, e1 := strconv.Atoi(c.F("turn"))
		lock, e2 := strconv.Atoi(c.F("lock"))
		if e1 != nil || e2 != nil || turn < 0 || turn > 6 || lock < 0 || lock > 1440 {
			return platform.UserError("Choose one of the offered values.")
		}
		nudge := c.F("nudge")
		if _, err := time.Parse("15:04", nudge); nudge != "" && err != nil {
			return platform.UserError("Enter the time as 21:00.")
		}
		if _, err := s.a.DB.Run("UPDATE journals SET turn=?,lock=?,mood=?,nudge=?,nudged=?,api=? WHERE user_id=?", turn, lock, c.F("mood") == "1", nudge, shift(u.today(), -1), c.F("api") == "1", u.uid); err != nil {
			return err
		}
		return c.Go("/app/privacy", "Saved.")
	})
	s.mine("POST /app/privacy/model", func(u *self, c *ctx) error {
		if c.F("on") != "1" {
			if _, err := s.a.DB.Run("UPDATE journals SET helper='',helper_ws=0,nightly=0 WHERE user_id=?", u.uid); err != nil {
				return err
			}
			return c.Go("/app/privacy", "Your entries are not sent to a language model.")
		}
		h := host(s.model(u.ws))
		if h == "" || c.F("host") != h { // the person agrees to what the page showed, not to what came later
			return platform.UserError("The connection changed. Read the page again before you agree.")
		}
		if _, err := s.a.DB.Run("UPDATE journals SET helper=?,helper_ws=?,nightly=?,made=? WHERE user_id=?", h, u.ws, c.F("nightly") == "1", shift(u.today(), -1), u.uid); err != nil {
			return err
		}
		return c.Go("/app/privacy", "The model may now help with your journal.")
	})
	s.mine("POST /app/privacy/moods", func(u *self, c *ctx) error {
		if err := s.secure(func(tx *sql.Tx) error {
			return execAll(tx, append([]string{"UPDATE days SET mood=0 WHERE user_id=?1", "UPDATE journals SET mood=0 WHERE user_id=?1"}, afterDelete...), u.uid)
		}); err != nil {
			return err
		}
		return c.Go("/app/privacy", "All moods were deleted, and mood is switched off.")
	})
	s.mine("POST /app/privacy/refused", func(u *self, c *ctx) error {
		if _, err := s.a.DB.Run("DELETE FROM refused WHERE user_id=?", u.uid); err != nil {
			return err
		}
		return c.Go("/app/facts", "Refused suggestions may appear again when you write about them.")
	})
	s.mine("POST /app/privacy/test", func(u *self, c *ctx) error {
		m, ok := s.helper(u)
		if !ok {
			return platform.UserError("Agree to the model first.")
		}
		if err := s.a.Spend(u.ws, "helps", 1); err != nil {
			return err
		}
		x, stop := context.WithTimeout(c.R.Context(), 40*time.Second)
		defer stop()
		if _, _, err := m.Chat(x, []agent.Message{{Role: "user", Content: "Answer with the word ready."}}, nil); err != nil {
			return modelProblem(err)
		}
		return c.Go("/app/privacy", "The model answers. No entry was sent for this test.")
	})
}
