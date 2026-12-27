package connectors

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// SpotifyRedirect is where Spotify sends the browser back. Nothing has to listen there:
	// the address is copied from the browser and pasted into Clipparr. Spotify accepts
	// plain HTTP for a loopback address only.
	SpotifyRedirect = "http://127.0.0.1:7979/spotify/callback"

	spotifyScopes = "playlist-read-private playlist-read-collaborative"
	playlistPage  = 50
	trackPage     = 100
	answerLimit   = 4 << 20
)

var (
	// ErrSpotifyDisconnected means there is no account to read from.
	ErrSpotifyDisconnected = errors.New("no Spotify account is connected; connect one in Settings → Connectors")
	// ErrPlaylist means Spotify does not give the content of a playlist.
	ErrPlaylist = errors.New("Spotify does not show this playlist; only your own and collaborative ones can be read")

	errClientID = errors.New("this does not look like a Client ID; copy it from your app in the Spotify dashboard")
	errAddress  = errors.New("this address holds no answer of Spotify; after accepting, copy the whole address from the browser")
	errStale    = errors.New("this address belongs to an earlier attempt; open Spotify again from this page")
	errRefused  = errors.New("Spotify refused the sign-in; check the Client ID and the redirect URI of your app, then try again")
	errDenied   = errors.New("Spotify denies access; the app owner needs Premium, and other accounts must be added in the app's User Management")

	clientID = regexp.MustCompile(`^[0-9a-zA-Z]{16,64}$`)
)

// Playlist is one playlist whose tracks can be read.
type Playlist struct {
	ID, Name, Owner string
	Tracks          int
}

// Track is one song of a playlist.
type Track struct {
	Title   string
	Artists []string
}

// Spotify reads the playlists of one account.
type Spotify struct {
	path              string
	client            *http.Client
	accounts, service string

	// mu guards the file and the fields below.
	mu      sync.Mutex
	access  string
	expires time.Time
	pending *attempt
	songs   map[string]songs
}

// stored is the content of the account's file.
type stored struct {
	ClientID string `json:"client_id"`
	Refresh  string `json:"refresh_token"`
}

type attempt struct {
	clientID, verifier, state string
}

// NewSpotify keeps the account in the file at path.
func NewSpotify(path string) *Spotify {
	return &Spotify{
		path: path, client: &http.Client{Timeout: 20 * time.Second},
		accounts: "https://accounts.spotify.com", service: "https://api.spotify.com/v1",
	}
}

// Connected reports whether an account is linked.
func (s *Spotify) Connected() (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	account, err := s.load()
	return account.Refresh != "", err
}

// Begin starts a sign-in for the app with this Client ID.
func (s *Spotify) Begin(id string) error {
	id = strings.TrimSpace(id)
	if !clientID.MatchString(id) {
		return errClientID
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = &attempt{id, rand.Text() + rand.Text(), rand.Text()}
	return nil
}

// AuthorizeURL is the Spotify page of the sign-in that was started, or empty.
func (s *Spotify) AuthorizeURL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return ""
	}
	challenge := sha256.Sum256([]byte(s.pending.verifier))
	return s.accounts + "/authorize?" + url.Values{
		"client_id": {s.pending.clientID}, "response_type": {"code"}, "redirect_uri": {SpotifyRedirect},
		"state": {s.pending.state}, "scope": {spotifyScopes}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])},
	}.Encode()
}

// Finish links the account with the address Spotify sent the browser to.
func (s *Spotify) Finish(ctx context.Context, address string) error {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil {
		return errAddress
	}
	answer := parsed.Query()
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.pending == nil || (answer.Has("state") && answer.Get("state") != s.pending.state):
		return errStale
	case answer.Has("error"):
		return errRefused
	case answer.Get("code") == "" || answer.Get("state") == "":
		return errAddress
	}
	err = s.token(ctx, stored{ClientID: s.pending.clientID}, url.Values{
		"grant_type": {"authorization_code"}, "code": {answer.Get("code")},
		"redirect_uri": {SpotifyRedirect}, "code_verifier": {s.pending.verifier},
	})
	if err != nil {
		return err
	}
	s.pending = nil
	return nil
}

// Disconnect forgets the account.
func (s *Spotify) Disconnect() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access, s.pending, s.songs = "", nil, nil
	if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("forget the Spotify account: %w", err)
	}
	return nil
}

// Playlists reads the page of playlists starting at offset. next is 0 after the last one.
// Those that only show their name are left out, so a page can hold fewer than others.
func (s *Spotify) Playlists(ctx context.Context, offset int) (found []Playlist, next int, err error) {
	type count struct {
		Total int `json:"total"`
	}
	var page struct {
		Next  string `json:"next"`
		Items []*struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Owner struct {
				Name string `json:"display_name"`
			} `json:"owner"`
			Content *count `json:"items"`
		} `json:"items"`
	}
	if err := s.get(ctx, "/me/playlists", nil, playlistPage, offset, &page); err != nil {
		return nil, 0, err
	}
	for _, list := range page.Items {
		if list != nil && list.Content != nil {
			found = append(found, Playlist{list.ID, list.Name, list.Owner.Name, list.Content.Total})
		}
	}
	if page.Next != "" {
		next = offset + playlistPage
	}
	return found, next, nil
}

// Tracks reads the page of songs of a playlist starting at offset. next is 0 after the
// last one. Podcast episodes and songs no longer available are left out.
func (s *Spotify) Tracks(ctx context.Context, playlist string, offset int) (found []Track, next int, err error) {
	var page struct {
		Next  string `json:"next"`
		Items []struct {
			Item *struct {
				Type    string `json:"type"`
				Name    string `json:"name"`
				Artists []struct {
					Name string `json:"name"`
				} `json:"artists"`
			} `json:"item"`
		} `json:"items"`
	}
	if err := s.get(ctx, "/playlists/"+url.PathEscape(playlist)+"/items", nil, trackPage, offset, &page); err != nil {
		return nil, 0, err
	}
	for _, row := range page.Items {
		if row.Item == nil || row.Item.Type != "track" || row.Item.Name == "" {
			continue
		}
		track := Track{Title: row.Item.Name}
		for _, artist := range row.Item.Artists {
			track.Artists = append(track.Artists, artist.Name)
		}
		found = append(found, track)
	}
	if page.Next != "" {
		next = offset + trackPage
	}
	return found, next, nil
}

func (s *Spotify) get(ctx context.Context, path string, query url.Values, limit, offset int, into any) error {
	if query == nil {
		query = url.Values{}
	}
	query.Set("limit", strconv.Itoa(limit))
	query.Set("offset", strconv.Itoa(offset))
	address := s.service + path + "?" + query.Encode()
	// A token can be revoked before its time: one refusal renews it.
	for renew := false; ; renew = true {
		token, err := s.accessToken(ctx, renew)
		if err != nil {
			return err
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return err
		}
		request.Header.Set("Authorization", "Bearer "+token)
		status, header, body, err := s.send(request)
		switch {
		case err != nil:
			return err
		case status == http.StatusUnauthorized && !renew:
			continue
		case strings.HasPrefix(path, "/playlists/") && (status == http.StatusForbidden || status == http.StatusNotFound):
			return ErrPlaylist
		case status == http.StatusForbidden:
			return errDenied
		case status == http.StatusTooManyRequests:
			return fmt.Errorf("Spotify asks to wait %s seconds before the next request", header.Get("Retry-After"))
		case status != http.StatusOK:
			return fmt.Errorf("Spotify answered with status %d; try again later", status)
		}
		if err := json.Unmarshal(body, into); err != nil {
			return fmt.Errorf("read the answer of Spotify: %w", err)
		}
		return nil
	}
}

func (s *Spotify) accessToken(ctx context.Context, renew bool) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !renew && s.access != "" && time.Now().Before(s.expires) {
		return s.access, nil
	}
	account, err := s.load()
	if err != nil {
		return "", err
	}
	if account.Refresh == "" {
		return "", ErrSpotifyDisconnected
	}
	err = s.token(ctx, account, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {account.Refresh}})
	return s.access, err
}

// token asks for tokens and keeps them. It is called with mu held.
func (s *Spotify) token(ctx context.Context, account stored, form url.Values) error {
	form.Set("client_id", account.ClientID)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.accounts+"/api/token", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	status, _, body, err := s.send(request)
	if err != nil {
		return err
	}
	var granted struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Seconds int    `json:"expires_in"`
		Error   string `json:"error"`
	}
	decoded := json.Unmarshal(body, &granted)
	switch {
	case status == http.StatusBadRequest && granted.Error == "invalid_grant" && account.Refresh != "":
		// The sign-in expired or was revoked: it cannot come back.
		s.access = ""
		if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("forget the Spotify account: %w", err)
		}
		return ErrSpotifyDisconnected
	case status == http.StatusBadRequest || status == http.StatusUnauthorized:
		return errRefused
	case status != http.StatusOK:
		return fmt.Errorf("Spotify answered the sign-in with status %d; try again later", status)
	case decoded != nil:
		return fmt.Errorf("read the answer of Spotify: %w", decoded)
	}
	// Spotify sends a new refresh token only when the old one stops working.
	if granted.Refresh != "" {
		account.Refresh = granted.Refresh
	}
	content, err := json.Marshal(account)
	if err != nil {
		return err
	}
	if err := save(s.path, string(content)); err != nil {
		return err
	}
	// A minute early, so that a token does not expire on the way.
	s.access, s.expires = granted.Access, time.Now().Add(time.Duration(granted.Seconds-60)*time.Second)
	return nil
}

func (s *Spotify) send(request *http.Request) (int, http.Header, []byte, error) {
	response, err := s.client.Do(request)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("Spotify cannot be reached; check the network: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, answerLimit))
	if err != nil {
		return 0, nil, nil, fmt.Errorf("read the answer of Spotify: %w", err)
	}
	return response.StatusCode, response.Header, body, nil
}

func (s *Spotify) load() (stored, error) {
	var account stored
	content, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return account, nil
	}
	if err != nil {
		return account, fmt.Errorf("read the Spotify account: %w", err)
	}
	if err := json.Unmarshal(content, &account); err != nil {
		return account, fmt.Errorf("%s is damaged; delete it and connect again: %w", s.path, err)
	}
	return account, nil
}
