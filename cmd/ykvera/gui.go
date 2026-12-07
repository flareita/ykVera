// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ykvera/internal/mount"
)

// The GUI talks to this hidden command over stdin/stdout with newline-delimited
// JSON. The first line is a guiRequest; every stdout line is a guiEvent or a
// final guiResponse. HID challenge-response stays in the GUI process (Swift),
// which owns the macOS Input Monitoring permission; this helper asks for it
// with a "hid" event and waits for a "hid_response" line on stdin.

type guiRequest struct {
	Action     string `json:"action"`
	File       string `json:"file"`
	Slot       int    `json:"slot"`
	PIM        int    `json:"pim"`
	Passphrase string `json:"passphrase"`

	// mount
	ReadOnly   bool   `json:"readonly"`
	MountPoint string `json:"mountpoint"`
	Force      bool   `json:"force"`

	// create
	Size     int64  `json:"size"`
	Cipher   string `json:"cipher"`
	FS       string `json:"fs"`
	Label    string `json:"label"`
	Quick    bool   `json:"quick"`
	NoFormat bool   `json:"no_format"`

	// Without the YubiKey (mount, change-password): Password is the typed
	// VeraCrypt password and replaces Slot and Passphrase.
	NoYubiKey bool   `json:"no_yubikey"`
	Password  string `json:"password"`

	// change-password
	NewPassphrase    string `json:"new_passphrase"`
	RemovePassphrase bool   `json:"remove_passphrase"`
	NewPIM           *int   `json:"new_pim,omitempty"`
	// NewNoYubiKey sets NewPassword as a plain VeraCrypt password, so the
	// volume no longer needs the YubiKey.
	NewNoYubiKey bool   `json:"new_no_yubikey"`
	NewPassword  string `json:"new_password"`
}

// checkPlainPassword validates the password fields of a request that does
// not use the YubiKey.
func checkPlainPassword(field, pw, phrase string) error {
	if pw == "" {
		return fmt.Errorf("%s is required without the YubiKey", field)
	}
	if phrase != "" {
		return fmt.Errorf("%s cannot be combined with a YubiKey passphrase", field)
	}
	return nil
}

type guiEvent struct {
	Event     string `json:"event"`
	Text      string `json:"text,omitempty"`
	Done      int64  `json:"done,omitempty"`
	Total     int64  `json:"total,omitempty"`
	Slot      int    `json:"slot,omitempty"`
	Challenge string `json:"challenge,omitempty"`
}

type guiResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	// Updated: the volume was updated from password format v1 to v2.
	Updated bool           `json:"updated,omitempty"`
	State   *mount.State   `json:"state,omitempty"`
	Volumes []*mount.State `json:"volumes,omitempty"`
}

type guiProtocol struct {
	enc *json.Encoder
	dec *json.Decoder
}

func (p *guiProtocol) emit(v any) error {
	return p.enc.Encode(v)
}

// hid sends the challenge to the GUI and returns the 20-byte HMAC response.
func (p *guiProtocol) hid(slot int, challenge []byte) ([]byte, error) {
	ev := guiEvent{
		Event:     "hid",
		Slot:      slot,
		Challenge: base64.StdEncoding.EncodeToString(challenge),
	}
	if err := p.emit(ev); err != nil {
		return nil, err
	}

	var resp struct {
		Response string `json:"hid_response"`
		Error    string `json:"hid_error"`
	}
	if err := p.dec.Decode(&resp); err != nil {
		return nil, fmt.Errorf("gui: waiting for the HID response: %w", err)
	}
	if resp.Error != "" {
		return nil, errors.New("gui: " + resp.Error)
	}
	b, err := base64.StdEncoding.DecodeString(resp.Response)
	if err != nil {
		return nil, fmt.Errorf("gui: invalid HID response: %w", err)
	}
	if len(b) != 20 {
		return nil, fmt.Errorf("gui: HID response is %d bytes, want 20", len(b))
	}
	return b, nil
}

// phraseQueue feeds the passphrases supplied by the GUI to the CLI code, which
// normally reads them from a terminal.
type phraseQueue struct {
	phrases []string
	next    int
}

func (q *phraseQueue) add(s string) {
	if s != "" {
		q.phrases = append(q.phrases, s)
	}
}

func (q *phraseQueue) read(prompt string) ([]byte, error) {
	if q.next >= len(q.phrases) {
		return nil, fmt.Errorf("gui: no passphrase supplied for %q", strings.TrimSpace(prompt))
	}
	s := q.phrases[q.next]
	q.next++
	return []byte(s), nil
}

// cmdGUI is the hidden entry point used by the macOS app.
func cmdGUI() error {
	return runGUI(os.Stdin, os.Stdout)
}

func runGUI(r io.Reader, w io.Writer) error {
	dec := json.NewDecoder(bufio.NewReader(r))
	var req guiRequest
	if err := dec.Decode(&req); err != nil {
		return fmt.Errorf("gui: invalid request: %w", err)
	}
	proto := &guiProtocol{enc: json.NewEncoder(w), dec: dec}

	// Commands print human-readable progress and status to stdout by default.
	// Keep stdout for the JSON protocol and send that text to stderr, which the
	// app shows in its log pane.
	oldStdout := os.Stdout
	os.Stdout = os.Stderr
	defer func() { os.Stdout = oldStdout }()

	oldRead := readSecret
	oldChallenge := challengeResponse
	oldProgress := createProgress
	defer func() {
		readSecret = oldRead
		challengeResponse = oldChallenge
		createProgress = oldProgress
	}()

	q := &phraseQueue{}
	readSecret = q.read
	challengeResponse = func(slot int, challenge []byte, _ func()) ([]byte, error) {
		return proto.hid(slot, challenge)
	}
	// Slot 2 is reserved on this YubiKey; the app and CLI default to slot 1.
	if req.Slot == 0 {
		req.Slot = 1
	}

	resp, err := runGUIAction(req, proto, q)
	if err != nil {
		resp = guiResponse{OK: false, Error: err.Error()}
	}
	return proto.emit(resp)
}

func runGUIAction(req guiRequest, proto *guiProtocol, q *phraseQueue) (guiResponse, error) {
	switch req.Action {
	case "mount":
		args := []string{"-pim", strconv.Itoa(req.PIM)}
		if req.NoYubiKey {
			if err := checkPlainPassword("password", req.Password, req.Passphrase); err != nil {
				return guiResponse{}, err
			}
			args = append(args, "-no-yubikey")
			q.add(req.Password)
		} else {
			args = append(args, "-slot", strconv.Itoa(req.Slot))
		}
		if req.ReadOnly {
			args = append(args, "-ro")
		}
		if req.MountPoint != "" {
			args = append(args, "-mountpoint", req.MountPoint)
		}
		if !req.NoYubiKey && req.Passphrase != "" {
			args = append(args, "-passphrase")
			q.add(req.Passphrase)
		}
		args = append(args, req.File)
		updated, err := mountVolume(args)
		if err != nil {
			return guiResponse{}, err
		}
		abs, err := filepath.Abs(req.File)
		if err != nil {
			return guiResponse{}, err
		}
		st, err := mount.Load(abs)
		if err != nil {
			return guiResponse{}, fmt.Errorf("mounted, but cannot read mount state: %w", err)
		}
		return guiResponse{OK: true, State: st, Updated: updated}, nil

	case "unmount":
		args := []string{}
		if req.Force {
			args = append(args, "-force")
		}
		args = append(args, req.File)
		if err := cmdUnmount(args); err != nil {
			return guiResponse{}, err
		}
		return guiResponse{OK: true}, nil

	case "list":
		all, err := mount.List()
		if err != nil {
			return guiResponse{}, err
		}
		return guiResponse{OK: true, Volumes: all}, nil

	case "create":
		if req.NoYubiKey {
			return guiResponse{}, errors.New("new volumes always use the YubiKey")
		}
		if req.Size <= 0 {
			return guiResponse{}, errors.New("size must be positive")
		}
		args := []string{
			"-slot", strconv.Itoa(req.Slot),
			"-pim", strconv.Itoa(req.PIM),
			"-size", strconv.FormatInt(req.Size, 10),
		}
		if req.Cipher != "" {
			args = append(args, "-cipher", req.Cipher)
		}
		if req.FS != "" {
			args = append(args, "-fs", req.FS)
		}
		if req.Label != "" {
			args = append(args, "-label", req.Label)
		}
		if req.Quick {
			args = append(args, "-quick")
		}
		if req.NoFormat {
			args = append(args, "-no-format")
		}
		if req.Passphrase != "" {
			args = append(args, "-passphrase")
			q.add(req.Passphrase)
			q.add(req.Passphrase) // create asks twice
		}
		args = append(args, req.File)
		createProgress = func(done, total int64) {
			_ = proto.emit(guiEvent{Event: "progress", Done: done, Total: total})
		}
		defer func() { createProgress = nil }()
		if err := cmdCreate(args); err != nil {
			return guiResponse{}, err
		}
		return guiResponse{OK: true}, nil

	case "show-password":
		return guiResponse{}, errors.New("show-password is only available from the command line")

	case "change-password":
		if req.NewPassphrase != "" && req.RemovePassphrase {
			return guiResponse{}, errors.New("new_passphrase and remove_passphrase are mutually exclusive")
		}
		if req.NewNoYubiKey && (req.NewPassphrase != "" || req.RemovePassphrase) {
			return guiResponse{}, errors.New("new_no_yubikey cannot be combined with new_passphrase or remove_passphrase")
		}
		args := []string{"-slot", strconv.Itoa(req.Slot), "-pim", strconv.Itoa(req.PIM)}
		if req.NewPIM != nil {
			args = append(args, "-new-pim", strconv.Itoa(*req.NewPIM))
		}
		// The current password is read before the new one.
		if req.NoYubiKey {
			if err := checkPlainPassword("password", req.Password, req.Passphrase); err != nil {
				return guiResponse{}, err
			}
			args = append(args, "-no-yubikey")
			q.add(req.Password)
		} else if req.Passphrase != "" {
			args = append(args, "-passphrase")
			q.add(req.Passphrase)
		}
		switch {
		case req.NewNoYubiKey:
			if req.NewPassword == "" {
				return guiResponse{}, errors.New("new_password is required with new_no_yubikey")
			}
			args = append(args, "-new-no-yubikey")
			q.add(req.NewPassword)
			q.add(req.NewPassword) // prompted twice
		case req.RemovePassphrase:
			args = append(args, "-no-new-passphrase")
		case req.NewPassphrase != "":
			args = append(args, "-new-passphrase")
			q.add(req.NewPassphrase)
			q.add(req.NewPassphrase) // prompted twice
		}
		args = append(args, req.File)
		updated, err := changePassword(args)
		if err != nil {
			return guiResponse{}, err
		}
		return guiResponse{OK: true, Updated: updated}, nil
	}
	return guiResponse{}, fmt.Errorf("unknown GUI action %q", req.Action)
}
