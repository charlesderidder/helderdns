package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

const (
	backupPrefix = "HDNSCFG1."
	backupRounds = 600000
	backupMax    = 2 << 20
)

var backupMagic = []byte("HDNSCFG1")

type backupPayload struct {
	Application string `json:"application"`
	Version     int    `json:"formatVersion"`
	Created     int64  `json:"created"`
	Config      Config `json:"config"`
}

func makeConfigBackup(c Config, password string) (string, error) {
	if len(password) < 12 || len(password) > 128 {
		return "", errors.New("gebruik een back-upwachtwoord van 12 tot 128 tekens")
	}
	plain, err := json.Marshal(backupPayload{Application: "HelderDNS", Version: 1, Created: time.Now().Unix(), Config: c})
	if err != nil {
		return "", err
	}
	if len(plain) > backupMax {
		return "", errors.New("configuratie is te groot voor één backup")
	}
	salt := make([]byte, 16)
	if _, err = io.ReadFull(rand.Reader, salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, backupRounds, 32)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nil, nonce, plain, backupMagic)
	blob := make([]byte, 0, len(backupMagic)+len(salt)+len(nonce)+len(sealed))
	blob = append(blob, backupMagic...)
	blob = append(blob, salt...)
	blob = append(blob, nonce...)
	blob = append(blob, sealed...)
	return backupPrefix + base64.RawStdEncoding.EncodeToString(blob), nil
}

func openConfigBackup(encoded, password string) (Config, error) {
	var zero Config
	if len(password) < 12 || len(password) > 128 || len(encoded) > backupMax*2 {
		return zero, errors.New("backup ongeldig of wachtwoord onjuist")
	}
	// Older dashboard downloads ended with a literal backslash and n.
	encoded = strings.TrimSuffix(strings.TrimSpace(encoded), "\\n")
	if !strings.HasPrefix(encoded, backupPrefix) {
		return zero, errors.New("dit is geen HelderDNS-configuratiebackup")
	}
	blob, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(encoded, backupPrefix))
	if err != nil || len(blob) < len(backupMagic)+16+12+16 || subtle.ConstantTimeCompare(blob[:len(backupMagic)], backupMagic) != 1 {
		return zero, errors.New("backup ongeldig of wachtwoord onjuist")
	}
	off := len(backupMagic)
	salt, nonce, ciphertext := blob[off:off+16], blob[off+16:off+28], blob[off+28:]
	key, err := pbkdf2.Key(sha256.New, password, salt, backupRounds, 32)
	if err != nil {
		return zero, errors.New("backup ongeldig of wachtwoord onjuist")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return zero, errors.New("backup ongeldig of wachtwoord onjuist")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return zero, errors.New("backup ongeldig of wachtwoord onjuist")
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, backupMagic)
	if err != nil {
		return zero, errors.New("backup ongeldig of wachtwoord onjuist")
	}
	var payload backupPayload
	dec := json.NewDecoder(bytes.NewReader(plain))
	dec.DisallowUnknownFields()
	if dec.Decode(&payload) != nil || dec.Decode(new(any)) != io.EOF || payload.Application != "HelderDNS" || payload.Version != 1 || payload.Created <= 0 {
		return zero, errors.New("de versleutelde backup heeft een onbekend of ongeldig formaat")
	}
	return validateBackupConfig(payload.Config)
}

func validateBackupConfig(c Config) (Config, error) {
	upgradePolicyDefaults(&c)
	if len(c.Rules) > maxRules || len(c.Records) > 1000 || len(c.Clients) > 2000 || len(c.Lists) > maxFeeds {
		return c, errors.New("backup overschrijdt de toegestane aantallen configuratie-items")
	}
	if c.Clients == nil {
		c.Clients = map[string]Client{}
	}
	if err := c.Settings.validate(); err != nil {
		return c, fmt.Errorf("instellingen in backup ongeldig: %w", err)
	}
	seenRules := make(map[string]bool, len(c.Rules))
	for i := range c.Rules {
		r := &c.Rules[i]
		domain, err := normalizeName(r.Domain)
		if err != nil || (r.Action != "block" && r.Action != "allow") {
			return c, errors.New("backup bevat een ongeldige domeinregel")
		}
		r.Domain, r.ID = domain, rand.Text()
		if r.Client != "" {
			r.Client, err = cleanIP(r.Client)
			if err != nil {
				return c, errors.New("backup bevat een ongeldige client in een regel")
			}
		}
		key := r.Client + "\x00" + domain
		if seenRules[key] {
			return c, errors.New("backup bevat dubbele regels voor hetzelfde domein en apparaat")
		}
		seenRules[key] = true
	}
	seenRecords := make(map[string]bool, len(c.Records))
	for i := range c.Records {
		r := &c.Records[i]
		domain, err := normalizeName(r.Domain)
		if err != nil {
			return c, errors.New("backup bevat een ongeldig lokaal domeinrecord")
		}
		r.Domain, r.ID = domain, rand.Text()
		r.IP, err = cleanIP(r.IP)
		if err != nil {
			return c, errors.New("backup bevat een ongeldig IP-adres in een lokaal record")
		}
		if seenRecords[domain] {
			return c, errors.New("backup bevat meerdere lokale records voor dezelfde naam")
		}
		seenRecords[domain] = true
	}
	clients := make(map[string]Client, len(c.Clients))
	for raw, profile := range c.Clients {
		ip, err := cleanIP(raw)
		if err != nil {
			return c, errors.New("backup bevat een ongeldig IP-adres bij een apparaatprofiel")
		}
		profile.Name = strings.TrimSpace(profile.Name)
		if profile.Name != "" && !cleanText(profile.Name, 64) {
			return c, errors.New("backup bevat een ongeldige apparaatnaam")
		}
		if !slices.Contains([]string{"", "monitor", "laptop", "smartphone", "tablet", "tv", "router", "speaker", "server", "gamepad-2", "watch"}, profile.Kind) {
			return c, errors.New("backup bevat een onbekend apparaattype")
		}
		clients[ip] = profile
	}
	c.Clients = clients
	seenURL := map[string]bool{}
	for i := range c.Lists {
		f := &c.Lists[i]
		f.Name = strings.TrimSpace(f.Name)
		if !cleanText(f.Name, 64) || (f.Kind != "general" && f.Kind != "security") || policyCategories[f.Category] == "" {
			return c, errors.New("backup bevat een ongeldige blokkeerlijst")
		}
		if err := validateFeedURL(f.URL); err != nil {
			return c, fmt.Errorf("blokkeerlijst in backup: %w", err)
		}
		if seenURL[f.URL] {
			return c, errors.New("backup bevat een dubbele blokkeerlijst")
		}
		seenURL[f.URL] = true
		f.ID, f.Count, f.Updated, f.Error = rand.Text(), 0, 0, ""
	}
	if err := validatePolicyConfig(&c); err != nil {
		return c, fmt.Errorf("beleidsschema in backup ongeldig: %w", err)
	}
	if c.PausedUntil < 0 {
		return c, errors.New("backup bevat een ongeldige pauzeduur")
	}
	if c.PausedUntil <= time.Now().Unix() {
		c.PausedUntil = 0
	}
	if c.PausedUntil > time.Now().Add(30*24*time.Hour).Unix() {
		return c, errors.New("backup bevat een ongeldige pauzeduur")
	}
	return c, nil
}
