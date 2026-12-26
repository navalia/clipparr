package web

// page is one empty screen of the app shell.
type page struct {
	Path    string
	Title   string
	Section string
	Empty   string
	Actions []action
}

// action is a toolbar button.
type action struct {
	Label string
	Icon  string
}

// navItem is a sidebar entry; its children show while its section is active.
type navItem struct {
	Label    string
	Icon     string
	Path     string
	Section  string
	Children []navItem
}

var navigation = []navItem{
	{Label: "Library", Icon: "library", Path: "library/videos", Section: "library", Children: []navItem{
		{Label: "Music Videos", Path: "library/videos"},
		{Label: "Concerts", Path: "library/concerts"},
	}},
	{Label: "Add New", Icon: "add", Path: "add", Section: "add"},
	{Label: "Activity", Icon: "activity", Path: "activity/queue", Section: "activity", Children: []navItem{
		{Label: "Queue", Path: "activity/queue"},
		{Label: "History", Path: "activity/history"},
	}},
	{Label: "Settings", Icon: "settings", Path: "settings", Section: "settings"},
	{Label: "System", Icon: "system", Path: "system", Section: "system"},
}

var libraryActions = []action{{"Rescan", "refresh"}, {"Sort", "sort"}, {"Filter", "filter"}}

var pages = []page{
	{Path: "library/videos", Title: "Music Videos", Section: "library", Empty: "No music videos yet.", Actions: libraryActions},
	{Path: "library/concerts", Title: "Concerts", Section: "library", Empty: "No concerts yet.", Actions: libraryActions},
	{Path: "add", Title: "Add New", Section: "add", Empty: "Paste a link or search YouTube."},
	{Path: "activity/queue", Title: "Queue", Section: "activity", Empty: "The queue is empty.", Actions: []action{{"Refresh", "refresh"}}},
	{Path: "activity/history", Title: "History", Section: "activity", Empty: "No history yet.", Actions: []action{{"Refresh", "refresh"}}},
	{Path: "settings", Title: "Settings", Section: "settings", Empty: "Nothing to configure yet.", Actions: []action{{"Save Changes", "save"}}},
	{Path: "system", Title: "System", Section: "system", Empty: "No system information yet.", Actions: []action{{"Refresh", "refresh"}}},
}
