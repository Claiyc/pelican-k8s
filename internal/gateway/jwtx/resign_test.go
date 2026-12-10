package jwtx

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gbrlsnchs/jwt/v3"
)

type testClaims struct {
	jwt.Payload
	ServerUUID  string   `json:"server_uuid"`
	UserUUID    string   `json:"user_uuid"`
	Permissions []string `json:"permissions"`
	Scope       string   `json:"scope"`
	UniqueID    string   `json:"unique_id"`
	Extra       string   `json:"file_path"`
}

func TestVerifyAndResign(t *testing.T) {
	node, agent := []byte("node-token"), []byte("agent-token")
	now := time.Now()
	in := testClaims{
		Payload:    jwt.Payload{Issuer: "https://panel", Audience: jwt.Audience{"https://wings"}, JWTID: "jti", IssuedAt: jwt.NumericDate(now), NotBefore: jwt.NumericDate(now.Add(-5 * time.Minute)), ExpirationTime: jwt.NumericDate(now.Add(10 * time.Minute))},
		ServerUUID: "srv", UserUUID: "usr", Permissions: []string{"websocket.connect", "*"}, Scope: "websocket", UniqueID: "u1", Extra: "/x.txt",
	}
	tok, err := jwt.Sign(in, jwt.NewHS256(node))
	if err != nil {
		t.Fatal(err)
	}
	claims, raw, err := Verify(tok, node)
	if err != nil {
		t.Fatal(err)
	}
	if claims.ServerUUID != "srv" || claims.UserUUID != "usr" || claims.Scope != "websocket" || !claims.HasPermission("websocket.connect") {
		t.Fatalf("claims %+v", claims)
	}
	if claims.HasPermission("admin.websocket.errors") {
		t.Fatal("* must not grant admin permissions")
	}
	if !claims.HasPermission("control.start") {
		t.Fatal("* grants non-admin permissions")
	}
	re, err := Resign(raw, agent)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Verify(re, node); err == nil {
		t.Fatal("re-signed token must not verify with the node key")
	}
	var out testClaims
	if _, err := jwt.Verify(re, jwt.NewHS256(agent), &out); err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(in)
	b, _ := json.Marshal(out)
	if string(a) != string(b) {
		t.Fatalf("claims changed:\n%s\n%s", a, b)
	}
	// Tampered / wrong key / expired.
	if _, _, err := Verify([]byte(strings.Replace(string(tok), "a", "b", 1)), node); err == nil {
		t.Fatal("tampered token accepted")
	}
	in.ExpirationTime = jwt.NumericDate(now.Add(-time.Minute))
	tok, _ = jwt.Sign(in, jwt.NewHS256(node))
	if _, _, err := Verify(tok, node); err == nil {
		t.Fatal("expired token accepted")
	}
}

// Wings v1.0.0 refuses a token whose nbf is ahead of its clock, so the gateway
// does too, and accepts one that becomes valid within the current second, as
// Wings compares in whole seconds.
func TestVerifyNotBefore(t *testing.T) {
	node := []byte("node-token")
	now := time.Now()
	signed := func(nbf *jwt.Time) []byte {
		tok, err := jwt.Sign(testClaims{Payload: jwt.Payload{NotBefore: nbf, ExpirationTime: jwt.NumericDate(now.Add(time.Hour))}}, jwt.NewHS256(node))
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	for name, nbf := range map[string]*jwt.Time{
		"none":        nil,
		"past":        jwt.NumericDate(now.Add(-NotBeforeSkew)),
		"this second": jwt.NumericDate(now),
	} {
		if _, _, err := Verify(signed(nbf), node); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	_, _, err := Verify(signed(jwt.NumericDate(now.Add(time.Minute))), node)
	if !errors.Is(err, ErrNotYetValid) || err.Error() != "jwt: nbf claim is invalid" {
		t.Fatalf("future nbf: err = %v", err)
	}
}

// Wings sends its JWT errors to the browser as they are, and the library's
// already start with "jwt: ", so Verify must not add the prefix again.
func TestVerifyErrorsCarryOneJWTPrefix(t *testing.T) {
	node := []byte("node-token")
	now := time.Now()
	signed := func(key []byte, exp time.Time) []byte {
		tok, err := jwt.Sign(testClaims{Payload: jwt.Payload{ExpirationTime: jwt.NumericDate(exp)}}, jwt.NewHS256(key))
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	tests := []struct {
		name  string
		token []byte
		want  string
	}{
		{"wrong key", signed([]byte("other"), now.Add(time.Minute)), "jwt: HMAC verification failed"},
		{"garbage", []byte("not-a-jwt"), "jwt: malformed token"},
		{"expired", signed(node, now.Add(-time.Minute)), "jwt: token expired"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := Verify(tt.token, node)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("Verify error = %v, want %q", err, tt.want)
			}
		})
	}
}
