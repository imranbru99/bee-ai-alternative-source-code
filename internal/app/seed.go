package app

import (
	"embed"
	"time"

	"github.com/imranbru99/bee-ai-alternative-source-code/internal/platform"
)

//go:embed demo/*.jpg
var demo embed.FS

type sample struct {
	ago                      int
	clock, place, text, kind string
	photo, zone              string
}

// The demo journal is invented. Olivia binds books, learns the cello and has a sister in Lisbon.
var samples = []sample{
	{366, "18:20", "Harbour", "First cello lesson. My teacher Jonas says the left hand comes later.", "note", "", ""},
	{365, "17:10", "Old Town", "It snowed all day and the whole street went quiet. I walked home the long way.", "note", "street", ""},
	{365, "21:40", "", "Made soup from the last leeks and read until late.", "note", "", ""},
	{74, "08:50", "Workshop", "Started on the parish register. Forty loose sheets and a spine that is mostly dust.", "note", "", ""},
	{74, "19:30", "", "Practised scales. The neighbours have not moved out yet.", "note", "", ""},
	{71, "12:15", "Allotment", "Dug the last potatoes with Tomas. He brought plum cake in a tin that once held screws.", "note", "", ""},
	{68, "20:10", "", "Called Mila. She has found a flat with a balcony the size of a chair.", "note", "", ""},
	{63, "09:30", "Workshop", "Ines started today. She folds more evenly than I do after twenty years.", "note", "", ""},
	{60, "18:45", "Harbour", "Lesson with Jonas. We only played long notes, and it was the best hour of the week.", "note", "", ""},
	{57, "22:30", "", "Rain on the roof window. Finished the book about lighthouses.", "note", "", ""},
	{52, "10:00", "Workshop", "Sewed the first twelve sections of the register. Linen thread, no hurry.", "note", "", ""},
	{49, "15:20", "Allotment", "Planted garlic. Tomas says it wants to be ignored.", "note", "", ""},
	{45, "19:15", "", "Cooked for Ines and her brother. We talked about paper until the candles were gone.", "note", "", ""},
	{40, "13:40", "Workshop", "The register has a new spine. It opens flat, which it has not done since 1911.", "note", "", ""},
	{38, "18:30", "Harbour", "Lesson with Jonas. My bow arm is learning to be heavy.", "note", "", ""},
	{33, "08:15", "Airport", "On the way to Lisbon with one bag and a box of marbled paper for Mila.", "note", "", ""},
	{33, "19:50", "Lisbon", "The balcony really is the size of a chair. We took turns.", "note", "", "Europe/Lisbon"},
	{32, "11:20", "Lisbon", "Walked along the river with Mila. A man was repairing a sail on the pavement.", "note", "river", "Europe/Lisbon"},
	{32, "21:15", "Lisbon", "Grilled fish and a long talk about our mother's recipe book. I will bind it for her birthday.", "note", "", "Europe/Lisbon"},
	{31, "10:05", "Sintra", "Took the train to Sintra. Fog in the gardens, and suddenly a peacock.", "note", "", "Europe/Lisbon"},
	{30, "17:40", "Lisbon", "Last evening. Mila cried a little at the station and then laughed at herself.", "note", "", "Europe/Lisbon"},
	{27, "09:10", "Workshop", "Back at the bench. Ines had finished the endpapers without me.", "note", "", ""},
	{24, "18:35", "Harbour", "Lesson with Jonas. He suggested a small concert in spring. I said maybe.", "note", "", ""},
	{21, "14:30", "Allotment", "Covered the beds with leaves. Tomas showed me how to sharpen the spade.", "note", "", ""},
	{17, "10:20", "Workshop", "The library asked about six atlases. Large, heavy, and worth it.", "note", "", ""},
	{16, "20:45", "", "Practised for an hour. The slow piece is starting to sound like a piece.", "note", "", ""},
	{13, "12:50", "Workshop", "Measured the atlases with Ines. The largest needs two people to turn a page.", "note", "", ""},
	{11, "19:20", "", "Mila rang with news: she got the job at the tile museum.", "note", "", ""},
	{9, "16:10", "Allotment", "Picked the first sprouts after the frost. Tomas was right about the garlic.", "note", "garden", ""},
	{8, "09:45", "Workshop", "First atlas taken apart. Someone hid a pressed fern at the map of Norway.", "note", "", ""},
	{6, "18:30", "Harbour", "Lesson with Jonas. The slow piece again, and then we talked about the concert.", "note", "", ""},
	{5, "13:15", "Workshop", "Washed the atlas pages. The water turned the colour of tea.", "note", "", ""},
	{4, "20:20", "", "Read my old notes from Lisbon and booked nothing. It was enough to look.", "note", "", ""},
	{3, "11:30", "Workshop", "Ines found a map with a sea monster and a coffee ring. We are keeping both.", "note", "", ""},
	{2, "19:40", "", "Practised the slow piece with the window open. Somebody clapped in the yard.", "spoken", "", ""},
	{1, "09:00", "", "Atlas delivery, reading room", "event", "", ""},
	{1, "09:35", "Workshop", "The atlas pages are dry and flat. I sewed the first section while Ines read the place names aloud.", "note", "bench", ""},
	{1, "12:40", "Workshop", "Lunch on the step with Tomas. He is building a cold frame from two old windows.", "note", "", ""},
	{1, "16:20", "", "I need to order linen thread before Friday, because the last roll is almost gone.", "device", "", ""},
	{1, "18:30", "Harbour", "Lesson with Jonas. I said yes to the spring concert, and my hands were cold for an hour.", "note", "", ""},
	{1, "22:10", "", "I prefer the slow piece to everything else we play. I am learning to let a note end by itself.", "spoken", "", ""},
}

var sampleToday = []sample{
	{0, "", "Workshop", "Second atlas on the bench. The glue came off in one long curl, which never happens.", "note", "", ""},
	{0, "", "", "Remember to send Mila the photo of the sea monster.", "spoken", "", ""},
}

// Seed adds sample records for the demo.
func Seed(a *platform.App, ws, owner int64) error {
	s, db := newService(a), a.DB
	if err := s.starter(ws, owner); err != nil {
		return err
	}
	if _, err := db.Run("UPDATE users SET timezone='Europe/Berlin' WHERE id=?", owner); err != nil {
		return err
	}
	user, err := db.One("SELECT * FROM users WHERE id=?", owner)
	if err != nil {
		return err
	}
	if _, err := s.self(user, ws); err != nil {
		return err
	}
	if _, err := db.Run("UPDATE journals SET mood=1,api=1 WHERE user_id=?", owner); err != nil {
		return err
	}
	u, err := s.self(user, ws)
	if err != nil {
		return err
	}
	for _, p := range [][2]string{{"Mila", "My sister, lives in Lisbon"}, {"Tomas", "Next plot at the allotment"}, {"Ines", "Works with me since the autumn"}} {
		if _, err := s.keepPerson(u, 0, p[0], p[1]); err != nil {
			return err
		}
	}
	put := func(x sample, at time.Time, day string) error {
		d := draft{Text: x.text, Place: x.place, Kind: x.kind, Zone: x.zone, At: at, Day: day, Quiet: x.ago > 1}
		if x.photo != "" {
			b, err := demo.ReadFile("demo/" + x.photo + ".jpg")
			if err != nil {
				return err
			}
			if d.Photo, err = readPicture(b); err != nil {
				return err
			}
		}
		_, _, err := s.add(u, d)
		return err
	}
	today := u.today()
	for _, x := range samples {
		loc := u.loc
		if x.zone != "" {
			loc = zone(x.zone)
		}
		day := shift(today, -x.ago)
		if x.ago > 300 { // the same date a year ago, also after a leap day
			t, _ := parseDay(today)
			day = shift(t.AddDate(-1, 0, 0).Format(iso), 365-x.ago)
		}
		at, _ := moment(day, x.clock, loc, u.turn())
		if err := put(x, at, day); err != nil {
			return err
		}
	}
	start, _ := moment(today, "03:00", u.loc, u.turn())
	gap := u.now.Sub(start) / time.Duration(len(sampleToday)+1)
	for i, x := range sampleToday {
		if err := put(x, start.Add(gap*time.Duration(i+1)), today); err != nil {
			return err
		}
	}
	for _, f := range [][2]string{{"fact", "I work as a bookbinder"}, {"fact", "My birthday is on 9 April"}, {"fact", "I sleep badly after coffee in the afternoon"}, {"todo", "Bind the recipe book for my mother"}} {
		if _, err := db.Insert("finds", Row{"user_id": owner, "kind": f[0], "text": f[1], "mark": mark(f[0], f[1]), "state": "kept", "created_at": platform.Now()}); err != nil {
			return err
		}
	}
	if _, err := db.Insert("finds", Row{"user_id": owner, "kind": "todo", "text": "Call the reading room about the sixth atlas", "mark": mark("todo", "Call the reading room about the sixth atlas"), "state": "done", "done_day": shift(today, -3), "created_at": platform.Now()}); err != nil {
		return err
	}
	for i, h := range []struct {
		name, why string
		days      []int
	}{{"Play the cello", "Ten minutes count", []int{1, 2, 4, 5, 6, 8, 11, 12, 13, 16, 17, 20, 23, 24, 25, 27}}, {"Go outside before noon", "", []int{1, 3, 4, 7, 9, 10, 14, 15, 18, 21, 22}}} {
		id, err := db.Insert("habits", Row{"user_id": owner, "name": h.name, "why": h.why, "created_at": platform.Now() - int64(40-i)*86400})
		if err != nil {
			return err
		}
		for _, d := range h.days {
			if _, err := db.Run("INSERT INTO ticks(habit_id,user_id,day) VALUES(?,?,?)", id, owner, shift(today, -d)); err != nil {
				return err
			}
		}
	}
	for i, m := range []int{0, 4, 4, 3, 2, 4, 5, 3, 4, 4, 3, 5, 3, 3, 2, 3, 4, 4, 3, 3, 4, 5, 3, 2, 4, 4, 3, 3, 4, 3, 2, 5, 5, 4} {
		if m > 0 {
			if _, err := db.Run("INSERT INTO days(user_id,day,mood) VALUES(?,?,?) ON CONFLICT(user_id,day) DO UPDATE SET mood=excluded.mood", owner, shift(today, -i), m); err != nil {
				return err
			}
		}
	}
	// one day is shared with a colleague
	mate := db.Int("SELECT id FROM users WHERE email='manager@demo.test'")
	day := shift(today, -9)
	sh, err := db.Insert("shares", Row{"user_id": owner, "workspace_id": ws, "to_user": mate, "day": day, "summary": 0, "until": u.now.AddDate(0, 0, 14).Unix(), "created_at": platform.Now()})
	if err != nil {
		return err
	}
	_, err = db.Run("INSERT INTO shared_entries(share_id,entry_id) SELECT ?,id FROM entries WHERE user_id=? AND day=?", sh, owner, day)
	return err
}
