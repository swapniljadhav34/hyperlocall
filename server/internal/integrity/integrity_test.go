package integrity

import (
	"strconv"
	"testing"
	"time"
)

// good builds a statement that passes every rule.
func good(now time.Time) payload {
	var p payload
	t := &p.TokenPayloadExternal
	t.RequestDetails.RequestPackageName = "com.example.pilot"
	t.RequestDetails.Nonce = "nonce-1"
	t.RequestDetails.TimestampMillis = strconv.FormatInt(now.UnixMilli(), 10)
	t.AppIntegrity.AppRecognitionVerdict = "PLAY_RECOGNIZED"
	t.AppIntegrity.PackageName = "com.example.pilot"
	t.DeviceIntegrity.DeviceRecognitionVerdict = []string{"MEETS_DEVICE_INTEGRITY"}
	return p
}

// TestJudge checks each rule refuses what it should.
func TestJudge(t *testing.T) {
	now := time.Now()
	if v := judge(good(now), "com.example.pilot", "nonce-1", now); !v.OK {
		t.Fatalf("a good statement was refused: %s", v.Detail)
	}
	cases := map[string]func(p *payload){
		"modified app": func(p *payload) { p.TokenPayloadExternal.AppIntegrity.AppRecognitionVerdict = "UNRECOGNIZED_VERSION" },
		"rooted phone": func(p *payload) {
			p.TokenPayloadExternal.DeviceIntegrity.DeviceRecognitionVerdict = []string{"MEETS_BASIC_INTEGRITY"}
		},
		"emulator":     func(p *payload) { p.TokenPayloadExternal.DeviceIntegrity.DeviceRecognitionVerdict = nil },
		"copied nonce": func(p *payload) { p.TokenPayloadExternal.RequestDetails.Nonce = "nonce-0" },
		"other app":    func(p *payload) { p.TokenPayloadExternal.RequestDetails.RequestPackageName = "com.evil" },
		"old statement": func(p *payload) {
			p.TokenPayloadExternal.RequestDetails.TimestampMillis = strconv.FormatInt(now.Add(-time.Hour).UnixMilli(), 10)
		},
		"broken time":     func(p *payload) { p.TokenPayloadExternal.RequestDetails.TimestampMillis = "x" },
		"package swapped": func(p *payload) { p.TokenPayloadExternal.AppIntegrity.PackageName = "com.evil" },
	}
	for name, change := range cases {
		p := good(now)
		change(&p)
		if v := judge(p, "com.example.pilot", "nonce-1", now); v.OK {
			t.Errorf("%s: should be refused", name)
		}
	}
}
