package library

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
)

// query is the state of a library page, held in the URL.
type query struct {
	View   string // "grid" or "table"
	Sort   string // "name", "date" or "size"
	Filter string
}

func parseQuery(values url.Values) query {
	parsed := query{View: "grid", Sort: "name", Filter: strings.TrimSpace(values.Get("q"))}
	if values.Get("view") == "table" {
		parsed.View = "table"
	}
	if sort := values.Get("sort"); sort == "date" || sort == "size" {
		parsed.Sort = sort
	}
	return parsed
}

// link returns the query string that changes one setting and keeps the others.
func (q query) link(key, value string) string {
	values := url.Values{"view": {q.View}, "sort": {q.Sort}}
	if q.Filter != "" {
		values.Set("q", q.Filter)
	}
	values.Set(key, value)
	return "?" + values.Encode()
}

// artist groups the files of one artist folder.
type artist struct {
	Name  string
	Count int
	Size  int64
	Added time.Time
}

// artistsOf groups items by artist, keeping artists whose name or any title matches.
// A folder without videos is an artist too, so that it can still be deleted.
func artistsOf(items []Item, folders []ArtistFolder, q query) []artist {
	needle := Fold(q.Filter)
	byName := map[string]*artist{}
	matches := map[string]bool{}
	for _, item := range items {
		group, ok := byName[item.Artist]
		if !ok {
			group = &artist{Name: item.Artist}
			byName[item.Artist] = group
		}
		group.Count++
		group.Size += item.Size
		if item.ModTime.After(group.Added) {
			group.Added = item.ModTime
		}
		if strings.Contains(Fold(item.Artist), needle) || strings.Contains(Fold(item.Title), needle) {
			matches[item.Artist] = true
		}
	}
	for _, folder := range folders {
		if _, ok := byName[folder.Name]; !ok {
			byName[folder.Name] = &artist{Name: folder.Name}
			matches[folder.Name] = strings.Contains(Fold(folder.Name), needle)
		}
	}
	var artists []artist
	for name, group := range byName {
		if matches[name] {
			artists = append(artists, *group)
		}
	}
	slices.SortFunc(artists, func(a, b artist) int {
		byFoldedName := cmp.Compare(Fold(a.Name), Fold(b.Name))
		switch q.Sort {
		case "date":
			return cmp.Or(b.Added.Compare(a.Added), byFoldedName)
		case "size":
			return cmp.Or(cmp.Compare(b.Size, a.Size), byFoldedName)
		}
		return cmp.Or(byFoldedName, cmp.Compare(a.Name, b.Name))
	})
	return artists
}

// FormatSize writes a byte count with a binary unit.
func FormatSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	value, suffix := float64(bytes), ""
	for _, next := range []string{"KiB", "MiB", "GiB", "TiB"} {
		value, suffix = value/unit, next
		if value < unit {
			break
		}
	}
	return fmt.Sprintf("%.1f %s", value, suffix)
}

// FormatDuration writes a duration as m:ss or h:mm:ss, or a dash when unknown.
func FormatDuration(d time.Duration) string {
	if d <= 0 {
		return "–"
	}
	total := int(d.Round(time.Second).Seconds())
	if total < 3600 {
		return fmt.Sprintf("%d:%02d", total/60, total%60)
	}
	return fmt.Sprintf("%d:%02d:%02d", total/3600, total/60%60, total%60)
}
