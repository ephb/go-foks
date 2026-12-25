//go:build chatfoks

// Copyright (c) 2025 ne43, Inc.
// Licensed under the MIT License. See LICENSE in the project root for details.

// This file lives only in the ephb/go-foks fork, for the chat-foks repo. It
// drives people's pictures (WIRE.md "User pictures": `kb avatar`) against
// real chatds on the test server: two users set their pictures and each
// sees the other's, in a team and in their direct conversation; someone
// outside the team is refused; a change and a removal reach the other
// user. Build chatd and kb first:
//
//	CHATD_TEST_BIN=<chatd.exe> KB_BIN=<kb.exe> go test -tags chatfoks \
//	    ./integration-tests/cli -run TestKbCLIUserAvatar
//
// With KB_AVATAR_HOLD=<dir> the test stops once both have a picture,
// writes info.txt there (each chatd's socket and token file, the names)
// and waits until a file named "done" is put there, at most
// KB_AVATAR_HOLD_MINUTES (60): for looking at it in kb-gui.

package cli

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// ringPNG is a w x h picture of one colour with a ring of another in
// the middle: a face one can tell from another at 20 px.
func ringPNG(t *testing.T, w, h int, bg, ring color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	cx, cy := float64(w)/2, float64(h)/2
	r := float64(min(w, h)) / 2
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			d2 := dx*dx + dy*dy
			c := bg
			if d2 < r*r*0.55 && d2 > r*r*0.2 {
				c = ring
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func TestKbCLIUserAvatar(t *testing.T) {
	kbBin := os.Getenv("KB_BIN")
	if kbBin == "" {
		t.Skip("KB_BIN is not set")
	}
	r := newAttRig(t)
	defer r.close()
	kb := func(c *chatdClient, args ...string) string {
		t.Helper()
		return kbRun(t, kbBin, c, "", args...)
	}
	// until runs kb until its output passes ok: a picture is put into
	// the conversations after `kb avatar` answered, and the other chatd
	// lists a conversation's pictures at most once a minute.
	until := func(what string, wait time.Duration, c *chatdClient, ok func(out string) bool, args ...string) string {
		t.Helper()
		deadline := time.Now().Add(wait)
		for {
			out := kb(c, args...)
			if ok(out) {
				return out
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: kb %v still says %q after %s", what, args, out, wait)
			}
			time.Sleep(2 * time.Second)
		}
	}
	isFile := func(out string) bool {
		st, err := os.Stat(strings.TrimSpace(out))
		return err == nil && st.Mode().IsRegular()
	}
	// middle is the colour in the middle of the picture at the path kb
	// printed, which must be a square JPEG of side px.
	middle := func(out string, side int) color.RGBA {
		t.Helper()
		data, err := os.ReadFile(strings.TrimSpace(out))
		require.NoError(t, err)
		img, err := jpeg.Decode(bytes.NewReader(data))
		require.NoError(t, err)
		require.Equal(t, side, img.Bounds().Dx())
		require.Equal(t, side, img.Bounds().Dy())
		cr, cg, cb, _ := img.At(side/2, side/2).RGBA()
		return color.RGBA{uint8(cr >> 8), uint8(cg >> 8), uint8(cb >> 8), 255}
	}
	near := func(got, want color.RGBA) bool {
		d := func(a, b uint8) int {
			if a > b {
				return int(a - b)
			}
			return int(b - a)
		}
		return d(got.R, want.R) < 40 && d(got.G, want.G) < 40 && d(got.B, want.B) < 40
	}

	var created struct {
		Team map[string]any `json:"team"`
	}
	r.alice.ok("create_team", map[string]any{"name": "Av_" + r.rnd}, &created)
	team := created.Team["value"].(string)
	merklePoke(t)
	r.alice.ok("team_add_member", map[string]any{"team": created.Team, "users": []string{r.bobNm}}, nil)
	merklePoke(t)
	var dm struct {
		Team map[string]any `json:"team"`
	}
	r.alice.ok("start_dm", map[string]any{"users": []string{r.bobNm}}, &dm)
	kb(r.alice, "chat", "send", team, "hello team")
	kb(r.alice, "chat", "send", "@"+r.bobNm, "hello bob")
	kb(r.bob, "chat", "send", team, "hello from bob")
	kb(r.alice, "chat", "ls")
	kb(r.bob, "chat", "ls")

	// --- nobody has one yet ---

	require.Contains(t, kb(r.alice, "avatar"), "You have no picture.")
	require.Contains(t, kb(r.alice, "avatar", "--of", r.bobNm, "--in", team), "has no picture")

	// --- alice sets hers; bob sees it in the team and in their DM ---

	red, blue := color.RGBA{200, 40, 40, 255}, color.RGBA{40, 60, 200, 255}
	green, yellow := color.RGBA{30, 150, 60, 255}, color.RGBA{240, 220, 40, 255}
	alicePNG := writeTemp(t, "alice.png", ringPNG(t, 600, 400, red, yellow))
	out := kb(r.alice, "avatar", alicePNG)
	t.Logf("alice: kb avatar <png>: %s", out)
	require.Contains(t, out, "Set your picture")
	mine := kb(r.alice, "avatar")
	require.True(t, isFile(mine), "alice's own: %q", mine)
	require.True(t, near(middle(mine, 256), red), "the middle of alice's own picture")

	seen := until("bob sees alice in the team", 90*time.Second, r.bob, isFile, "avatar", "--of", r.aliceNm, "--in", team)
	t.Logf("bob: alice's picture in the team: %s", strings.TrimSpace(seen))
	require.True(t, near(middle(seen, 256), red), "alice's picture as bob sees it")
	seen = until("bob sees alice in the DM", 90*time.Second, r.bob, isFile, "avatar", "--of", r.aliceNm, "--in", "@"+r.aliceNm)
	require.True(t, near(middle(seen, 256), red), "alice's picture in the DM")
	// However her name is spelled.
	require.True(t, isFile(kb(r.bob, "avatar", "--of", "@"+strings.ToUpper(r.aliceNm), "--in", team)))

	// --- bob sets his; alice sees it ---

	bobPNG := writeTemp(t, "bob.png", ringPNG(t, 300, 300, green, blue))
	require.Contains(t, kb(r.bob, "avatar", bobPNG), "Set your picture")
	seen = until("alice sees bob in the team", 90*time.Second, r.alice, isFile, "avatar", "--of", r.bobNm, "--in", team)
	require.True(t, near(middle(seen, 256), green), "bob's picture as alice sees it")
	seen = until("alice sees bob in the DM", 90*time.Second, r.alice, isFile, "avatar", "--of", r.bobNm, "--in", "@"+r.bobNm)
	require.True(t, near(middle(seen, 256), green), "bob's picture in the DM")

	// --- someone outside the team is refused ---

	daveCfg := newTestAgent(t)
	dave := startChatdFresh(t, daveCfg.cfgFlags)
	dave.ok("subscribe", map[string]any{"app": 1}, nil)
	dave.signupOverWire(vHost(t, 4).Addr, "dave_"+r.rnd, "dave av")
	dave.event("user_changed", 10*time.Second)
	merklePoke(t)
	merklePoke(t)
	_, errOut, code := kbRunCode(t, kbBin, dave, "", "avatar", "--of", r.aliceNm, "--in", team)
	t.Logf("dave (not in the team): exit %d, %s", code, strings.TrimSpace(errOut))
	require.NotEqual(t, 0, code)

	// --- a team made later gets the picture with alice's first message ---

	var later struct {
		Team map[string]any `json:"team"`
	}
	r.alice.ok("create_team", map[string]any{"name": "Av2_" + r.rnd}, &later)
	team2 := later.Team["value"].(string)
	merklePoke(t)
	r.alice.ok("team_add_member", map[string]any{"team": later.Team, "users": []string{r.bobNm}}, nil)
	merklePoke(t)
	kb(r.alice, "chat", "send", team2, "a new team")
	seen = until("bob sees alice in the new team", 90*time.Second, r.bob, isFile, "avatar", "--of", r.aliceNm, "--in", team2)
	require.True(t, near(middle(seen, 256), red), "alice's picture in the new team")

	if dir := os.Getenv("KB_AVATAR_HOLD"); dir != "" {
		minutes := 60
		if v := os.Getenv("KB_AVATAR_HOLD_MINUTES"); v != "" {
			n, err := strconv.Atoi(v)
			require.NoError(t, err)
			minutes = n
		}
		require.NoError(t, os.MkdirAll(dir, 0o700))
		info := fmt.Sprintf("ALICE=%s\nALICE_SOCKET=tcp://%s\nALICE_TOKEN_FILE=%s\nBOB=%s\nBOB_SOCKET=tcp://%s\nBOB_TOKEN_FILE=%s\nTEAM=%s\nTEAM2=%s\n",
			r.aliceNm, r.alice.addr, r.alice.tokenFile, r.bobNm, r.bob.addr, r.bob.tokenFile, team, team2)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "info.txt"), []byte(info), 0o600))
		t.Logf("holding:\n%s", info)
		deadline := time.Now().Add(time.Duration(minutes) * time.Minute)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(filepath.Join(dir, "done")); err == nil {
				_ = os.Remove(filepath.Join(dir, "done"))
				break
			}
			if _, err := os.Stat(filepath.Join(dir, "poke")); err == nil {
				_ = os.Remove(filepath.Join(dir, "poke"))
				merklePoke(t)
			}
			time.Sleep(500 * time.Millisecond)
		}
		return
	}

	// --- alice changes hers, then takes it away ---

	alice2 := writeTemp(t, "alice2.png", ringPNG(t, 200, 500, yellow, red))
	require.Contains(t, kb(r.alice, "avatar", alice2), "Set your picture")
	require.True(t, near(middle(kb(r.alice, "avatar"), 200), yellow), "alice's own new picture")
	seen = until("bob sees alice's new picture", 2*time.Minute, r.bob, func(out string) bool {
		if !isFile(out) {
			return false
		}
		data, err := os.ReadFile(strings.TrimSpace(out))
		if err != nil {
			return false
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		return err == nil && cfg.Width == 200
	}, "avatar", "--of", r.aliceNm, "--in", team)
	require.True(t, near(middle(seen, 200), yellow), "alice's new picture as bob sees it")

	require.Contains(t, kb(r.alice, "avatar", "--clear"), "Removed your picture.")
	require.Contains(t, kb(r.alice, "avatar"), "You have no picture.")
	until("bob sees that alice has none", 2*time.Minute, r.bob, func(out string) bool {
		return strings.Contains(out, "has no picture")
	}, "avatar", "--of", r.aliceNm, "--in", team)
	until("... in the DM too", 2*time.Minute, r.bob, func(out string) bool {
		return strings.Contains(out, "has no picture")
	}, "avatar", "--of", r.aliceNm, "--in", "@"+r.aliceNm)
	// Bob's own is untouched.
	require.True(t, isFile(kb(r.bob, "avatar")))
}
