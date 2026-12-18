// Package updates is HyperLocall's own over-the-air update server for the three phone apps (G14).
// It speaks the Expo Updates protocol v1, so the apps use the free expo-updates library pointed at
// our Go server: no Expo account and no paid service.
//
// This file holds the pure parts: hashing, the manifest, the multipart answer, signing and
// rollout buckets. The HTTP handlers and storage are in updates.go.
package updates

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"hash/fnv"
	"mime/multipart"
	"net/textproto"
	"time"
)

// Asset is one file of an update as the manifest lists it.
type Asset struct {
	Hash          string `json:"hash"`
	Key           string `json:"key"`
	ContentType   string `json:"contentType"`
	FileExtension string `json:"fileExtension,omitempty"`
	URL           string `json:"url"`
}

// Manifest is the body of the "manifest" part.
type Manifest struct {
	ID             string         `json:"id"`
	CreatedAt      string         `json:"createdAt"`
	RuntimeVersion string         `json:"runtimeVersion"`
	LaunchAsset    Asset          `json:"launchAsset"`
	Assets         []Asset        `json:"assets"`
	Metadata       map[string]any `json:"metadata"`
	Extra          map[string]any `json:"extra"`
}

// Directive types.
const (
	NoUpdateAvailable  = "noUpdateAvailable"
	RollBackToEmbedded = "rollBackToEmbedded"
)

// HashOf is the protocol's asset hash: base64url (no padding) of the SHA-256 of the bytes.
func HashOf(b []byte) string {
	sum := sha256.Sum256(b)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// KeyOf is the asset's storage key: hex SHA-256, so the same file is stored once.
func KeyOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// WithBase returns the manifest with every asset URL prefixed by the server's public address.
func (m Manifest) WithBase(base string) Manifest {
	m.LaunchAsset.URL = base + m.LaunchAsset.URL
	assets := make([]Asset, len(m.Assets))
	for i, a := range m.Assets {
		a.URL = base + a.URL
		assets[i] = a
	}
	m.Assets = assets
	return m
}

// InRollout reports whether a device takes an update rolled out to pct% of devices. The bucket is a
// stable hash of the device's eas-client-id and the update id, so each update picks a fresh slice of
// devices and a device keeps its answer. A device with no id gets an update only at 100%.
func InRollout(clientID, updateID string, pct int) bool {
	if pct >= 100 {
		return true
	}
	if pct <= 0 || clientID == "" {
		return false
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(clientID + "/" + updateID))
	return int(h.Sum32()%100) < pct
}

// ParseKey reads an RSA private key in PEM (PKCS#1 or PKCS#8).
func ParseKey(pemText string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemText))
	if block == nil {
		return nil, errors.New("updates: the signing key is not PEM")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("updates: the signing key is not RSA")
	}
	return rk, nil
}

// Sign returns the expo-signature header value for a part body (RSA PKCS#1 v1.5 over SHA-256).
func Sign(key *rsa.PrivateKey, body []byte) (string, error) {
	sum := sha256.Sum256(body)
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`sig="%s", keyid="main", alg="rsa-v1_5-sha256"`, base64.StdEncoding.EncodeToString(sig)), nil
}

// Body builds the multipart/mixed answer with one part named "manifest" or "directive" and returns
// it with its content type. key may be nil (no signature asked for or none set).
func Body(name string, part any, key *rsa.PrivateKey) ([]byte, string, error) {
	js, err := json.Marshal(part)
	if err != nil {
		return nil, "", err
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"`, name))
	h.Set("Content-Type", "application/json; charset=utf-8")
	if key != nil {
		sig, err := Sign(key, js)
		if err != nil {
			return nil, "", err
		}
		h.Set("expo-signature", sig)
	}
	pw, err := mw.CreatePart(h)
	if err != nil {
		return nil, "", err
	}
	if _, err := pw.Write(js); err != nil {
		return nil, "", err
	}
	if err := mw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), "multipart/mixed; boundary=" + mw.Boundary(), nil
}

// Directive is the body of a "directive" part.
// at is when the rollback was decided (the app compares it with what it last ran).
func Directive(kind string, at time.Time) map[string]any {
	d := map[string]any{"type": kind}
	if kind == RollBackToEmbedded {
		d["parameters"] = map[string]any{"commitTime": at.UTC().Format("2006-01-02T15:04:05.000Z")}
	}
	return d
}

type rsaKey = rsa.PrivateKey

// Candidate is a published update as the picker sees it (newest first).
type Candidate struct {
	ID         string
	Status     string
	RolloutPct int
}

// Pick decides the answer for a device: ("manifest", update id) or ("directive", kind). The newest
// live update the device's rollout bucket includes wins; paused and rolled-back ones are skipped. A
// device running a rolled-back update with nothing live to move to goes back to its embedded build.
func Pick(list []Candidate, current, clientID string) (string, string) {
	rolledBack := false
	for _, c := range list {
		if c.ID == current && c.Status == "rolled_back" {
			rolledBack = true
		}
	}
	for _, c := range list {
		if c.Status != "live" || !InRollout(clientID, c.ID, c.RolloutPct) {
			continue
		}
		if c.ID == current {
			return "directive", NoUpdateAvailable
		}
		return "manifest", c.ID
	}
	if rolledBack {
		return "directive", RollBackToEmbedded
	}
	return "directive", NoUpdateAvailable
}
