package web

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
	{Label: "Add New", Icon: "add", Path: "add", Section: "add", Children: []navItem{
		{Label: "Search", Path: "add"},
		{Label: "Discover", Path: "add/discover"},
		{Label: "Playlists", Path: "add/playlists"},
		{Label: "Spotify", Path: "add/spotify"},
	}},
	{Label: "Activity", Icon: "activity", Path: "activity/queue", Section: "activity", Children: []navItem{
		{Label: "Queue", Path: "activity/queue"},
		{Label: "History", Path: "activity/history"},
	}},
	{Label: "Settings", Icon: "settings", Path: "settings/media", Section: "settings", Children: []navItem{
		{Label: "Media Management", Path: "settings/media"},
		{Label: "Profiles", Path: "settings/profiles"},
		{Label: "Connectors", Path: "settings/connectors"},
		{Label: "General", Path: "settings/general"},
	}},
	{Label: "System", Icon: "system", Path: "system/status", Section: "system", Children: []navItem{
		{Label: "Status", Path: "system/status"},
		{Label: "Logs", Path: "system/logs"},
	}},
}
