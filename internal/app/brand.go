// Package app contains the product modules.
package app

import "github.com/imranbru99/bee-ai-alternative-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Dogear", Tagline: "Your days, kept and findable",
	Description: "Dogear is a self-hosted day journal. Give it a line, a picture or your calendar, and it keeps a page for each day with a short summary, the people and places in it, and an answer when you ask what happened. Only you can open it.",
	Repo:        "https://github.com/imranbru99/bee-ai-alternative-source-code",
	Features: []platform.Feature{
		{Icon: "book", Title: "A page for every day", Text: "Type, dictate or add a picture. Entries line up by time, and a short summary links each sentence to the entries it comes from."},
		{Icon: "check", Title: "You have the last word", Text: "Correct a summary and it stays corrected. Facts, people and to-dos are only suggestions until you say yes, and a refused one does not come back."},
		{Icon: "search", Title: "Ask what happened", Text: "“When did I last see Mila?” The answer links to the days. When you never wrote about it, Dogear says so."},
		{Icon: "chart", Title: "What it adds up to", Text: "Weeks, months, this day in earlier years and a year book to print. Habits show gaps without counting streaks."},
		{Icon: "plug", Title: "Your own devices", Text: "A phone shortcut or a script can send lines to a private address. Calendar files and earlier exports can be read in."},
		{Icon: "shield", Title: "Closed to everybody else", Text: "Owners and administrators cannot open your journal in the app. It locks when you walk away, and you can delete a day, a person or all of it."},
	},
	FAQ: []platform.QA{
		{Q: "Who can read my journal?", A: "In the app, only you. A colleague or a link sees a day only when you share it, and only the entries you picked. The person who runs the server can technically read the database and its backups, because entries are not encrypted with a key of your own. Run it yourself or choose somebody you trust."},
		{Q: "Do I need a language model?", A: "No. Without one, summaries are picked from your own sentences, and search, suggestions, reviews and export work. With one, summaries and answers are written in full sentences. Your entries go to a model only after you agreed to that exact model."},
		{Q: "Does it listen all day?", A: "No. Dictation starts when you press the button, shows a red bar while it runs and stops when you leave the page. Some browsers send the sound to their maker to turn it into text."},
		{Q: "Does it work with the Bee wearable?", A: "No. Dogear has no connection to Bee or its hardware. Your own devices can send text to a private address."},
		{Q: "Can I leave again?", A: "Yes. The export holds Markdown, JSON and your pictures, and another Dogear can read it."},
		{Q: "Does it give health advice?", A: "No. It does not diagnose or judge. When an entry suggests that you are in danger, it shows contacts for local help to you and tells nobody."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Pocket", Blurb: "For one or two people.", Limits: map[string]int64{"pictures": 60, "helps": 60, "seats": 2}, Perks: []string{"Writing without a limit", "60 pictures a month", "60 model requests a month", "2 seats"}},
		{Key: "home", Name: "Desk", Blurb: "For a household or a small group.", Price: 900, Limits: map[string]int64{"pictures": 2000, "helps": 2000, "seats": 10}, Perks: []string{"Writing without a limit", "2,000 pictures a month", "2,000 model requests a month", "10 seats"}},
		{Key: "org", Name: "Shelf", Blurb: "For schools, clubs and companies.", Price: 4900, Limits: map[string]int64{"pictures": -1, "helps": -1, "seats": -1}, Perks: []string{"Writing without a limit", "Unlimited pictures", "Unlimited model requests", "Unlimited seats"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/days", Label: "Days", Icon: "book", Min: "viewer"}, {Href: "/app/ask", Label: "Ask", Icon: "search", Min: "viewer"}, {Href: "/app/people", Label: "People", Icon: "users", Min: "viewer"}, {Href: "/app/facts", Label: "About me", Icon: "file", Min: "viewer"}, {Href: "/app/todos", Label: "To-dos", Icon: "check", Min: "viewer"}, {Href: "/app/habits", Label: "Habits", Icon: "clock", Min: "viewer"}, {Href: "/app/shared", Label: "Shared days", Icon: "share", Min: "viewer"}, {Href: "/app/devices", Label: "Devices", Icon: "plug", Min: "viewer"}, {Href: "/app/files", Label: "Files and deletion", Icon: "folder", Min: "viewer"}, {Href: "/app/privacy", Label: "Privacy", Icon: "shield", Min: "viewer"}, {Href: "/app/questions", Label: "Questions", Icon: "chat", Min: "viewer"}, {Href: "/app/helplines", Label: "Local help", Icon: "help", Min: "viewer"},
	},
	Metrics: map[string]string{"pictures": "pictures", "helps": "model requests"},
	Post: platform.Post{Title: "One line a day is enough", Summary: "A journal survives when it asks for very little.",
		Body: "Most journals end in the second week. The reason is seldom a lack of time. It is the feeling that an entry has to be long, wise and complete.\n\nTry one line instead. Write what you would want to know in a year: who was there, what you ate, what the weather did to the plan. A single true detail brings back more of the day than a page of thoughts about it.\n\nSkip days without catching up. A gap says nothing bad about you. Dogear never counts days in a row and never reminds you of the ones you missed."},
	About:     []string{"People fold the corner of a page to find it again. Days deserve the same.", "We think a journal should ask for very little, never decide what you meant, and be able to forget."},
	DocsIntro: "Send entries from your own devices, read your days, and manage the questions of a workspace.",
}
