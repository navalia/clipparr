package auth

// section is where the account lives in settings.json.
const section = "login"

// account is the only user of the app. The zero value means "not set up yet".
type account struct {
	User     string   `json:"user"`
	Password password `json:"password"`
	// Key signs session cookies; a new one signs everybody out.
	Key []byte `json:"session_key"`
	// LocalBypass is "Authentication required: disabled for local addresses".
	LocalBypass bool `json:"disabled_for_local_addresses"`
}
