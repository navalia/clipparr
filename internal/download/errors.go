package download

import (
	"fmt"
	"strings"
)

// Failure is a message fit for the user, with a stable code and the underlying cause.
type Failure struct {
	Code    string
	Message string
	Cause   error
}

func (f *Failure) Error() string {
	if f.Cause == nil {
		return f.Message
	}
	return fmt.Sprintf("%s: %v", f.Message, f.Cause)
}

func (f *Failure) Unwrap() error { return f.Cause }

// knownOutput maps text in yt-dlp's output to what to tell the user.
var knownOutput = []struct{ fragment, code, message string }{
	{"not a bot", "bot_check", "YouTube asks to confirm you are not a bot. Wait a while, or connect an account under Settings → Connectors."},
	{"confirm your age", "age_restricted", "This video is age restricted and needs a signed-in account: connect one under Settings → Connectors."},
	{"Private video", "private", "This video is private."},
	{"members-only", "members_only", "This video is for channel members only."},
	{"Join this channel", "members_only", "This video is for channel members only."},
	{"not available in your country", "region", "This video is blocked in your region."},
	{"Video unavailable", "unavailable", "This video is unavailable or was removed."},
	{"No space left on device", "disk_full", "The disk is full. Free some space and retry."},
	{"Unable to download", "network", "YouTube could not be reached. Check the network and try again."},
}

// Explain turns the output of a failed yt-dlp run into a Failure.
func Explain(output string, cause error) *Failure {
	for _, known := range knownOutput {
		if strings.Contains(output, known.fragment) {
			return &Failure{known.code, known.message, cause}
		}
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	return &Failure{"yt-dlp", "yt-dlp failed: " + lines[len(lines)-1] + " — if it keeps failing, update yt-dlp under System → Status.", cause}
}

// CookieArguments passes the cookies file to yt-dlp, only when it exists.
func CookieArguments(path string, exists func(string) bool) []string {
	if path == "" || !exists(path) {
		return nil
	}
	return []string{"--cookies", path}
}
