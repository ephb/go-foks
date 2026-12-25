// Copyright (c) 2025 ne43, Inc.
// Licensed under the MIT License. See LICENSE in the project root for details.

//go:build !ios

// Package piv is the part of github.com/go-piv/piv-go/v2/piv that libyubi
// uses. Everywhere but on iOS it is that package under another import
// path: the types are aliases, so values pass freely between the two.
//
// piv-go talks to the card through PC/SC with cgo, and iOS has no PC/SC
// framework, so there piv-go does not compile. On iOS this package has
// the same names with no card behind them (piv_ios.go): the client builds,
// and every attempt to reach a YubiKey fails with ErrUnsupported.
package piv

import (
	upstream "github.com/go-piv/piv-go/v2/piv"
)

type (
	Algorithm       = upstream.Algorithm
	AuthErr         = upstream.AuthErr
	ECDSAPrivateKey = upstream.ECDSAPrivateKey
	Key             = upstream.Key
	KeyAuth         = upstream.KeyAuth
	Metadata        = upstream.Metadata
	PINPolicy       = upstream.PINPolicy
	Slot            = upstream.Slot
	TouchPolicy     = upstream.TouchPolicy
	YubiKey         = upstream.YubiKey
)

const (
	AlgorithmEC256 = upstream.AlgorithmEC256

	PINPolicyNever  = upstream.PINPolicyNever
	PINPolicyOnce   = upstream.PINPolicyOnce
	PINPolicyAlways = upstream.PINPolicyAlways

	TouchPolicyNever = upstream.TouchPolicyNever
)

var (
	DefaultPIN = upstream.DefaultPIN
	DefaultPUK = upstream.DefaultPUK
	// DefaultManagementKey is piv-go's slice itself, not a copy.
	DefaultManagementKey = upstream.DefaultManagementKey
	ErrNotFound          = upstream.ErrNotFound
)

func Cards() ([]string, error) { return upstream.Cards() }

func Open(card string) (*YubiKey, error) { return upstream.Open(card) }

func RetiredKeyManagementSlot(key uint32) (Slot, bool) {
	return upstream.RetiredKeyManagementSlot(key)
}
