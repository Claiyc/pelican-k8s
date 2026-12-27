// Package jwtx verifies Panel-issued JWTs with the node token and re-signs
// their claims unchanged with an agent token (ARCHITECTURE.md 5.4).
package jwtx

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gbrlsnchs/jwt/v3"
)

// Claims are the fields the gateway itself needs to look at.
type Claims struct {
	jwt.Payload
	ServerUUID  string   `json:"server_uuid"`
	UserUUID    string   `json:"user_uuid"`
	Permissions []string `json:"permissions"`
	Scope       string   `json:"scope"`
	UniqueID    string   `json:"unique_id"`
}

// ErrExpired is returned for expired tokens.
var ErrExpired = errors.New("jwt: token expired")

// ErrNotYetValid is returned for tokens whose nbf is still ahead. It is the
// library's error, which Wings (since v1.0.0) sends for such tokens too.
var ErrNotYetValid = jwt.ErrNbfValidation

// NotBeforeSkew is how far before now the gateway dates the nbf of a token it
// issues. Wings checks nbf against its own clock, in whole seconds, and an
// agent's node clock can be behind the gateway's; the Panel dates its tokens
// five minutes back for the same reason (NodeJWTService).
const NotBeforeSkew = 5 * time.Minute

// Verify checks the signature with key, the expiry and the not-before time
// (as Wings does), and returns the claims together with the raw payload for
// re-signing.
func Verify(token []byte, key []byte) (*Claims, json.RawMessage, error) {
	var raw json.RawMessage
	_, err := jwt.Verify(token, jwt.NewHS256(key), &raw)
	if err != nil {
		// The library's errors already start with "jwt: " ("jwt: malformed
		// token"), and Wings sends them to the browser as they are.
		return nil, nil, err
	}
	var c Claims
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, nil, fmt.Errorf("jwt: payload: %w", err)
	}
	now := time.Now()
	if c.ExpirationTime != nil && now.After(c.ExpirationTime.Time) {
		return nil, nil, ErrExpired
	}
	if c.NotBefore != nil && jwt.NumericDate(now).Before(c.NotBefore.Time) {
		return nil, nil, ErrNotYetValid
	}
	return &c, raw, nil
}

// Resign signs the raw payload with key, preserving every claim.
func Resign(raw json.RawMessage, key []byte) ([]byte, error) {
	return jwt.Sign(raw, jwt.NewHS256(key))
}

// HasPermission mirrors Wings' permission check ("*" grants non-admin permissions).
func (c *Claims) HasPermission(p string) bool {
	for _, k := range c.Permissions {
		if k == p || (k == "*" && !strings.HasPrefix(p, "admin.")) {
			return true
		}
	}
	return false
}
