// Package connectors links Clipparr to accounts on other services.
package connectors

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

var (
	errNotCookies  = errors.New("this is not a cookies.txt file in the Netscape format; export it again from the browser")
	errNotSignedIn = errors.New("these cookies hold no signed-in YouTube session; sign in to YouTube in the browser, then export again")
)

// sessionCookies are the names that only a signed-in browser has.
var sessionCookies = map[string]bool{"SID": true, "__Secure-1PSID": true, "__Secure-3PSID": true, "LOGIN_INFO": true}

// youtubeCookies keeps only the lines of YouTube and Google, so that nothing else the
// browser exported is stored.
//
// It returns an error when content is not a cookies file or holds no signed-in session.
func youtubeCookies(content string) (string, error) {
	kept := []string{"# Netscape HTTP Cookie File"}
	parsed, signedIn := false, false
	lines := bufio.NewScanner(strings.NewReader(content))
	lines.Buffer(nil, len(content)+1)
	for lines.Scan() {
		line := strings.TrimRight(lines.Text(), "\r")
		fields := strings.Split(strings.TrimPrefix(line, "#HttpOnly_"), "\t")
		if len(fields) != 7 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		parsed = true
		domain := strings.TrimPrefix(strings.ToLower(fields[0]), ".")
		youtube := within(domain, "youtube.com")
		if !youtube && !within(domain, "google.com") {
			continue
		}
		signedIn = signedIn || (youtube && sessionCookies[fields[5]])
		kept = append(kept, line)
	}
	switch {
	case !parsed:
		return "", errNotCookies
	case !signedIn:
		return "", errNotSignedIn
	}
	return strings.Join(kept, "\n") + "\n", nil
}

func within(domain, parent string) bool {
	return domain == parent || strings.HasSuffix(domain, "."+parent)
}

// save replaces the file in one step, readable by its owner only.
func save(path, content string) error {
	temporary := path + ".tmp"
	// A leftover keeps its old permissions, so it is never reused.
	if err := os.Remove(temporary); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the leftover %s: %w", temporary, err)
	}
	file, err := os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("save the cookies: %w", err)
	}
	_, writeErr := file.WriteString(content)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return errors.Join(fmt.Errorf("write %s: %w", temporary, err), os.Remove(temporary))
	}
	if err := os.Rename(temporary, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}
