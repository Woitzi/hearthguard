package protocol

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"time"
)

// Abgleich zwischen den PCs eines Kindes (ohne Eltern-PC): Jeder Agent
// schickt seine eigenen Zählerstände per UDP an die anderen. Die Nachricht
// ist mit einem Schlüssel je Kind verschlüsselt und signiert (AES-256-GCM),
// den nur die Eltern-App und die Agenten kennen (root-only gespeichert). Wiederholte oder
// alte Nachrichten schaden nicht: pro Gerät und Tag zählt der höchste Stand.

// PeerPort: UDP-Port des Abgleichs (über 1024 – unter Fedora/Bazzite im
// Heimnetz ohnehin offen; die Einrichtung gibt ihn zusätzlich frei).
const PeerPort = 47474

// MaxPeerPacket: größer ist ein Bericht nie.
const MaxPeerPacket = 2048

// PeerReport: eigene Gesamtstände eines Geräts (Tag → Sekunden).
type PeerReport struct {
	DeviceID string         `json:"device_id"`
	Totals   map[string]int `json:"totals"`
	Sent     time.Time      `json:"sent"`
}

// SealReport verschlüsselt und signiert einen Bericht (AES-256-GCM mit dem
// Schlüssel des Kindes): Fremde – auch in einem fremden WLAN – sehen weder
// Geräte-ID noch Zeiten, und Fälschungen fallen auf. Aufbau: Nonce, dann
// verschlüsseltes JSON samt Prüfsumme.
func SealReport(key []byte, r PeerReport) ([]byte, error) {
	aead, err := newAEAD(key)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	pkt := aead.Seal(nonce, nonce, body, nil)
	if len(pkt) > MaxPeerPacket {
		return nil, errors.New("Bericht zu groß")
	}
	return pkt, nil
}

// OpenReport prüft und entschlüsselt, bevor irgendetwas gelesen wird.
func OpenReport(key, pkt []byte) (PeerReport, error) {
	var r PeerReport
	aead, err := newAEAD(key)
	if err != nil {
		return r, err
	}
	if len(pkt) <= aead.NonceSize()+aead.Overhead() || len(pkt) > MaxPeerPacket {
		return r, errors.New("ungültiger Bericht")
	}
	body, err := aead.Open(nil, pkt[:aead.NonceSize()], pkt[aead.NonceSize():], nil)
	if err != nil {
		return r, errors.New("Bericht nicht von diesem Kind oder verändert")
	}
	err = json.Unmarshal(body, &r)
	return r, err
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("kein gültiger Schlüssel")
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}
