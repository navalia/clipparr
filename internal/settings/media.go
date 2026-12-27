package settings

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Naming says how new files are named.
type Naming struct {
	// ReplaceIllegal swaps characters a file name cannot hold for lookalikes; off removes them.
	ReplaceIllegal bool   `json:"replace_illegal_characters"`
	Colon          string `json:"colon_replacement"`
	// Format names music videos, ConcertFormat names concerts.
	Format        string `json:"file_format"`
	ConcertFormat string `json:"concert_file_format"`
}

// ForConcerts returns the naming with Format set to the one for concerts.
func (n Naming) ForConcerts() Naming {
	n.Format = n.ConcertFormat
	return n
}

// Media is the Media Management page.
type Media struct {
	Naming
	DeleteEmptyFolders bool   `json:"delete_empty_folders"`
	SkipSpaceCheck     bool   `json:"skip_free_space_check"`
	MinimumFreeMiB     uint64 `json:"minimum_free_mib"`
	AnalyseFiles       bool   `json:"analyse_video_files"`
	Rescan             string `json:"rescan"`
	FileDate           string `json:"file_date"`
	// RecycleBin is where deleted files go; empty deletes them for good.
	RecycleBin string `json:"recycling_bin"`
	// RecycleDays is how long they stay there; 0 keeps them.
	RecycleDays    int    `json:"recycling_bin_days"`
	SetPermissions bool   `json:"set_permissions"`
	FolderMode     string `json:"folder_mode"`
	Group          string `json:"group"`
}

// Choice is one entry of a list.
type Choice struct {
	ID    string
	Label string
}

var (
	// Colons lists the ways to replace ":", the default first.
	Colons = []Choice{
		{"lookalike", "Lookalike (：)"}, {"smart", "Smart Replace"}, {"delete", "Delete"},
		{"dash", "Replace with Dash"}, {"space-dash", "Replace with Space Dash"},
		{"space-dash-space", "Replace with Space Dash Space"},
	}
	// Rescans lists when the library is read again besides on request and after downloads.
	Rescans = []Choice{{"manual", "Only manually and after downloads"}, {"hourly", "Every hour"}, {"daily", "Every day"}}
	// FileDates lists what a downloaded file is dated.
	FileDates = []Choice{{"none", "None"}, {"upload", "YouTube upload date"}}
)

// Tokens are what a file format may use.
var Tokens = []string{"{Artist}", "{Title}", "{Year}"}

var (
	token      = regexp.MustCompile(`\{[^{}]*\}`)
	folderMode = regexp.MustCompile(`^7[0-7]{2}$`)
)

// DefaultNaming matches the files already in the library.
func DefaultNaming() Naming {
	return Naming{ReplaceIllegal: true, Colon: "lookalike", Format: "{Artist} ~ {Title}", ConcertFormat: "{Artist} ~ {Title}"}
}

// DefaultMedia is how the app behaves until something is changed.
func DefaultMedia() Media {
	return Media{Naming: DefaultNaming(), MinimumFreeMiB: 2048, AnalyseFiles: true, Rescan: "manual",
		FileDate: "none", FolderMode: "775"}
}

// Every returns the pause between automatic rescans; zero means none.
func (m Media) Every() time.Duration {
	switch m.Rescan {
	case "hourly":
		return time.Hour
	case "daily":
		return 24 * time.Hour
	}
	return 0
}

// Modes returns the permissions of new folders and files, when they are to be set.
func (m Media) Modes() (folder, file os.FileMode, set bool) {
	value, err := strconv.ParseUint(m.FolderMode, 8, 32)
	if !m.SetPermissions || err != nil {
		return 0, 0, false
	}
	folder = os.FileMode(value).Perm()
	return folder, folder &^ 0o111, true
}

// GroupID returns the group new files are given, or -1 to leave it.
//
// It returns an error when the group does not exist.
func (m Media) GroupID() (int, error) {
	if !m.SetPermissions || m.Group == "" {
		return -1, nil
	}
	if id, err := strconv.Atoi(m.Group); err == nil && id >= 0 {
		return id, nil
	}
	group, err := user.LookupGroup(m.Group)
	if err != nil {
		return -1, fmt.Errorf("the group %q does not exist: %w", m.Group, err)
	}
	return strconv.Atoi(group.Gid)
}

// Validate reports the first value that cannot be used. The recycling bin is checked
// by the library, which knows its folders.
func (m Media) Validate() error {
	known := func(choices []Choice, id string) bool {
		return slices.ContainsFunc(choices, func(c Choice) bool { return c.ID == id })
	}
	switch {
	case !known(Colons, m.Colon) || !known(Rescans, m.Rescan) || !known(FileDates, m.FileDate):
		return errors.New("choose a value from each list")
	case m.MinimumFreeMiB > 1<<30:
		return errors.New("the minimum free space is too large")
	case m.RecycleDays < 0 || m.RecycleDays > 3650:
		return errors.New("the cleanup days must be between 0 and 3650")
	case m.SetPermissions && !folderMode.MatchString(m.FolderMode):
		return errors.New("the folder mode must be three digits starting with 7, such as 775")
	}
	if err := validateFormat("music video", m.Format); err != nil {
		return err
	}
	if err := validateFormat("concert", m.ConcertFormat); err != nil {
		return err
	}
	group, err := m.GroupID()
	if err != nil {
		return err
	}
	groups, err := os.Getgroups()
	if err != nil {
		return fmt.Errorf("read the groups of the app: %w", err)
	}
	if group >= 0 && os.Getuid() != 0 && group != os.Getgid() && !slices.Contains(groups, group) {
		return fmt.Errorf("the app is not a member of group %s, so it cannot give files to it", m.Group)
	}
	return nil
}

func validateFormat(kind, format string) error {
	switch {
	case !strings.Contains(format, "{Title}"):
		return fmt.Errorf("the %s file format must contain {Title}", kind)
	case strings.ContainsAny(format, `/\*:?"<>|`) || strings.HasPrefix(format, "."):
		return fmt.Errorf(`the %s file format cannot start with a dot or contain / \ * : ? " < > |`, kind)
	}
	for _, found := range token.FindAllString(format, -1) {
		if !slices.Contains(Tokens, found) {
			return fmt.Errorf("%s is not a token; use %s", found, strings.Join(Tokens, ", "))
		}
	}
	return nil
}

func (s *Store) media() (Media, error) {
	current := DefaultMedia()
	current.ConcertFormat = ""
	err := s.read("media", &current)
	// Settings saved with a single format used it for concerts too.
	if current.ConcertFormat == "" {
		current.ConcertFormat = current.Format
	}
	return current, err
}

// Media returns the Media Management settings.
func (s *Store) Media() Media {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	current, err := s.media()
	if err != nil {
		return DefaultMedia() // Open checked the section, so this cannot happen.
	}
	return current
}

type profiles struct {
	Default string `json:"default"`
}

// Profile returns the default quality profile; empty means the first one.
func (s *Store) Profile() string {
	var current profiles
	if err := s.Read("profiles", &current); err != nil {
		return ""
	}
	return current.Default
}

var errNumber = errors.New("minimum free space and cleanup days must be whole numbers")
