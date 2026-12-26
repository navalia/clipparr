package web

// action is a toolbar button.
type action struct {
	Label string
	Icon  string
}

// placeholderScreen is a screen whose feature is not built yet.
type placeholderScreen struct {
	page    Page
	empty   string
	actions []action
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

var placeholders = []placeholderScreen{
	{Page{"Add New", "add", "add"}, "Paste a link or search YouTube.", nil},
	{Page{"Queue", "activity", "activity/queue"}, "The queue is empty.", []action{{"Refresh", "refresh"}}},
	{Page{"History", "activity", "activity/history"}, "No history yet.", []action{{"Refresh", "refresh"}}},
	{Page{"Settings", "settings", "settings"}, "Nothing to configure yet.", []action{{"Save Changes", "save"}}},
	{Page{"System", "system", "system"}, "No system information yet.", []action{{"Refresh", "refresh"}}},
}
