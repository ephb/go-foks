// Copyright (c) 2025 ne43, Inc.
// Licensed under the MIT License. See LICENSE in the project root for details.

//go:build ios

// Package piv on iOS: the names libyubi uses from
// github.com/go-piv/piv-go/v2/piv, with no card behind them. piv-go needs
// PC/SC, which iOS does not have, so it cannot be imported here. The
// types and values are copies of piv-go v2's (the mock card uses them);
// Cards, Open and every YubiKey method fail with ErrUnsupported.
package piv

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"strconv"
)

// ErrUnsupported is what every card operation returns on iOS.
var ErrUnsupported = errors.New("YubiKeys are not supported on iOS")

type Slot struct {
	Key    uint32
	Object uint32
}

func (s Slot) String() string {
	return strconv.FormatUint(uint64(s.Key), 16)
}

// RetiredKeyManagementSlot gives the slots 0x82 to 0x95, as piv-go does.
func RetiredKeyManagementSlot(key uint32) (Slot, bool) {
	if key < 0x82 || key > 0x95 {
		return Slot{}, false
	}
	return Slot{Key: key, Object: 0x5fc10d + (key - 0x82)}, true
}

type Algorithm int

const (
	AlgorithmEC256 Algorithm = iota + 1
)

type PINPolicy int

const (
	PINPolicyNever PINPolicy = iota + 1
	PINPolicyOnce
	PINPolicyAlways
)

type TouchPolicy int

const (
	TouchPolicyNever TouchPolicy = iota + 1
)

var (
	DefaultPIN           = "123456"
	DefaultPUK           = "12345678"
	DefaultManagementKey = []byte{
		0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08,
		0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08,
		0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08,
	}
	ErrNotFound = errors.New("data object or application not found")
)

type AuthErr struct {
	Retries int
}

func (v AuthErr) Error() string {
	r := "retries"
	if v.Retries == 1 {
		r = "retry"
	}
	return fmt.Sprintf("verification failed (%d %s remaining)", v.Retries, r)
}

type Key struct {
	Algorithm   Algorithm
	PINPolicy   PINPolicy
	TouchPolicy TouchPolicy
}

type KeyAuth struct {
	PIN       string
	PINPrompt func() (pin string, err error)
	PINPolicy PINPolicy
}

type Metadata struct {
	ManagementKey *[]byte
}

// ECDSAPrivateKey is never made on iOS: only a card hands one out.
type ECDSAPrivateKey struct {
	pub *ecdsa.PublicKey
}

func (k *ECDSAPrivateKey) Public() crypto.PublicKey { return k.pub }

func (k *ECDSAPrivateKey) Sign(io.Reader, []byte, crypto.SignerOpts) ([]byte, error) {
	return nil, ErrUnsupported
}

func (k *ECDSAPrivateKey) SharedKey(*ecdsa.PublicKey) ([]byte, error) {
	return nil, ErrUnsupported
}

// YubiKey is never made on iOS: Open always fails.
type YubiKey struct{}

func Cards() ([]string, error) { return nil, ErrUnsupported }

func Open(string) (*YubiKey, error) { return nil, ErrUnsupported }

func (yk *YubiKey) Close() error { return nil }

func (yk *YubiKey) Serial() (uint32, error) { return 0, ErrUnsupported }

func (yk *YubiKey) Attest(Slot) (*x509.Certificate, error) { return nil, ErrUnsupported }

func (yk *YubiKey) GenerateKey([]byte, Slot, Key) (crypto.PublicKey, error) {
	return nil, ErrUnsupported
}

func (yk *YubiKey) PrivateKey(Slot, crypto.PublicKey, KeyAuth) (crypto.PrivateKey, error) {
	return nil, ErrUnsupported
}

func (yk *YubiKey) VerifyPIN(string) error { return ErrUnsupported }

func (yk *YubiKey) SetPIN(string, string) error { return ErrUnsupported }

func (yk *YubiKey) SetPUK(string, string) error { return ErrUnsupported }

func (yk *YubiKey) SetManagementKey([]byte, []byte) error { return ErrUnsupported }

func (yk *YubiKey) SetRetries([]byte, string, int, int) error { return ErrUnsupported }

func (yk *YubiKey) Metadata(string) (*Metadata, error) { return nil, ErrUnsupported }

func (yk *YubiKey) SetMetadata([]byte, *Metadata) error { return ErrUnsupported }
