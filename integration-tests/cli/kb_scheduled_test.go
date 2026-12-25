//go:build chatfoks

// Copyright (c) 2025 ne43, Inc.
// Licensed under the MIT License. See LICENSE in the project root for details.

// This file lives only in the ephb/go-foks fork, for the chat-foks repo. It
// drives scheduled messages ("send later", WIRE.md "Scheduled messages")
// with the kb CLI and over the wire against two real chatds on the test
// server: a message scheduled a few seconds ahead arrives at its time and
// once; one that is cancelled never arrives; one that is edited and sent
// now arrives with the new text; one whose time passes while chatd is
// stopped goes when chatd starts again and is marked late; and an
// exploding one starts its lifetime when it is delivered. Build chatd and
// kb first, then:
//
//	CHATD_TEST_BIN=<chatd.exe> KB_BIN=<kb.exe> go test -tags chatfoks \
//	    ./integration-tests/cli -run TestKbCLIScheduled
//
// Nothing here needs a FOKS server change: chatd keeps the messages in its
// state folder and makes an ordinary send at the time.

package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestKbCLIScheduled(t *testing.T) {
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
	toBob, toAlice := "@"+r.bobNm, "@"+r.aliceNm
	// A time a few seconds ahead, as `--at` takes it (RFC 3339, so the
	// test does not depend on this machine's time zone).
	in := func(d time.Duration) string { return time.Now().Add(d).Format(time.RFC3339) }
	read := func(c *chatdClient, conv string) string {
		t.Helper()
		return kb(c, "chat", "read", conv, "--peek")
	}
	waitRead := func(c *chatdClient, conv, want string, within time.Duration) string {
		t.Helper()
		var got string
		require.Eventually(t, func() bool {
			got = read(c, conv)
			return strings.Contains(got, want)
		}, within, 500*time.Millisecond, "kb chat read %s never showed %q; last:\n%s", conv, want, got)
		return got
	}
	type item struct {
		ID           string `json:"id"`
		Conversation string `json:"conversation"`
		Body         string `json:"body"`
		SendAtMs     int64  `json:"send_at_ms"`
		State        string `json:"state"`
		HeldBy       string `json:"held_by"`
	}
	list := func(c *chatdClient) []item {
		t.Helper()
		var items []item
		require.NoError(t, json.Unmarshal([]byte(kb(c, "chat", "scheduled", "--json")), &items))
		return items
	}

	// The DM exists before anything is scheduled into it.
	out := kb(r.alice, "chat", "send", toBob, "hello", "bob")
	require.Contains(t, out, "Sent to ")
	waitRead(r.bob, toAlice, "hello bob", 30*time.Second)

	// --- refusals ---

	_, errOut, code := kbRunCode(t, kbBin, r.alice, "", "chat", "send", toBob, "--at", "soon", "x")
	t.Logf("kb chat send --at soon: exit %d, stderr %q", code, errOut)
	require.Equal(t, 2, code)
	require.Contains(t, errOut, "is not a time")
	_, errOut, code = kbRunCode(t, kbBin, r.alice, "", "chat", "send", toBob, "--at", in(-time.Hour), "x")
	t.Logf("kb chat send --at an hour ago: exit %d, stderr %q", code, errOut)
	require.Equal(t, 2, code)
	require.Contains(t, errOut, "has passed")
	require.Empty(t, list(r.alice))

	// --- a message a few seconds ahead arrives at its time, once ---

	r.alice.ok("subscribe", map[string]any{"app": 1}, nil)
	scheduledAt := time.Now()
	out = kb(r.alice, "chat", "send", toBob, "--at", in(8*time.Second), "good", "morning", "bob")
	t.Logf("kb chat send --at +8s:\n%s", out)
	require.Contains(t, out, "Scheduled for ")
	require.Contains(t, out, "This computer sends it then")
	items := list(r.alice)
	t.Logf("kb chat scheduled --json: %+v", items)
	require.Len(t, items, 1)
	require.Equal(t, "scheduled", items[0].State)
	require.Equal(t, "device", items[0].HeldBy)
	require.Equal(t, "good morning bob", items[0].Body)
	text := kb(r.alice, "chat", "scheduled")
	t.Logf("kb chat scheduled:\n%s", text)
	require.Contains(t, text, items[0].ID)
	require.Contains(t, text, "good morning bob")
	// Bob's chatd knows nothing of it: the server has not seen it.
	require.Empty(t, list(r.bob))
	require.NotContains(t, read(r.bob, toAlice), "good morning bob")

	got := waitRead(r.bob, toAlice, "good morning bob", 40*time.Second)
	took := time.Since(scheduledAt)
	t.Logf("arrived %.1f s after it was scheduled 8 s ahead; bob reads:\n%s", took.Seconds(), got)
	require.GreaterOrEqual(t, took, 6*time.Second, "it went before its time")
	require.Equal(t, 1, strings.Count(got, "good morning bob"))
	require.Empty(t, list(r.alice))
	require.Contains(t, kb(r.alice, "chat", "scheduled"), "No scheduled messages.")
	// The sender sees it as an ordinary message of hers.
	require.Contains(t, read(r.alice, toBob), "good morning bob")

	// The event, and the record: sent, on time, without the text.
	type schedRow struct {
		ID     string `json:"id"`
		Body   string `json:"body"`
		State  string `json:"state"`
		HeldBy string `json:"held_by"`
		SendAt int64  `json:"send_at"`
		SentAt int64  `json:"sent_at"`
		Late   bool   `json:"late"`
	}
	sent := func(c *chatdClient) []schedRow {
		var v struct {
			Items []schedRow `json:"items"`
		}
		c.ok("list_scheduled", map[string]any{"include_sent": true}, &v)
		return v.Items
	}
	rows := sent(r.alice)
	t.Logf("list_scheduled include_sent: %+v", rows)
	require.Len(t, rows, 1)
	require.Equal(t, "sent", rows[0].State)
	require.Empty(t, rows[0].Body)
	require.False(t, rows[0].Late)
	require.GreaterOrEqual(t, rows[0].SentAt, rows[0].SendAt)
	require.Less(t, rows[0].SentAt-rows[0].SendAt, int64(30_000))

	// Later rounds: it stays one message.
	time.Sleep(3 * time.Second)
	require.Equal(t, 1, strings.Count(read(r.bob, toAlice), "good morning bob"))

	// --- cancelled before its time: it never arrives ---

	kb(r.alice, "chat", "send", toBob, "--at", in(6*time.Second), "never", "sent")
	items = list(r.alice)
	require.Len(t, items, 1)
	out = kb(r.alice, "chat", "scheduled", "cancel", items[0].ID)
	t.Logf("kb chat scheduled cancel: %s", out)
	require.Contains(t, out, "Cancelled "+items[0].ID)
	require.Contains(t, out, "never sent")
	require.Empty(t, list(r.alice))
	_, errOut, code = kbRunCode(t, kbBin, r.alice, "", "chat", "scheduled", "cancel", items[0].ID)
	t.Logf("a second cancel: exit %d, stderr %q", code, errOut)
	require.NotEqual(t, 0, code)
	require.Contains(t, errOut, "no scheduled message with that id")

	// --- edited, then sent now ---

	kb(r.alice, "chat", "send", toBob, "--at", in(time.Hour), "first", "draft")
	items = list(r.alice)
	require.Len(t, items, 1)
	id := items[0].ID
	out = kb(r.alice, "chat", "scheduled", "edit", id, "--at", in(2*time.Hour), "the", "final", "text")
	t.Logf("kb chat scheduled edit: %s", out)
	require.Contains(t, out, "Changed "+id)
	items = list(r.alice)
	require.Equal(t, "the final text", items[0].Body)
	require.Greater(t, items[0].SendAtMs, time.Now().Add(110*time.Minute).UnixMilli())
	out = kb(r.alice, "chat", "scheduled", "send-now", id)
	t.Logf("kb chat scheduled send-now: %s", out)
	require.Contains(t, out, "Sent to ")
	got = waitRead(r.bob, toAlice, "the final text", 30*time.Second)
	require.NotContains(t, got, "first draft")
	require.Empty(t, list(r.alice))
	// The cancelled one's time is over by now: it did not go.
	require.NotContains(t, read(r.bob, toAlice), "never sent")

	// --- the api's field ---

	apiReq, err := json.Marshal(map[string]any{"method": "send", "params": map[string]any{"options": map[string]any{
		"channel":    map[string]any{"name": r.aliceNm + "," + r.bobNm, "members_type": "impteamnative"},
		"message":    map[string]any{"body": "from the api, later"},
		"kb_send_at": in(time.Hour)}}})
	require.NoError(t, err)
	apiOut := kbRun(t, kbBin, r.alice, string(apiReq), "chat", "api")
	t.Logf("kb chat api send with kb_send_at: %s", apiOut)
	var apiAns struct {
		Result struct {
			Message     string `json:"message"`
			KbScheduled struct {
				ID     string `json:"id"`
				HeldBy string `json:"held_by"`
			} `json:"kb_scheduled"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(apiOut), &apiAns))
	require.Equal(t, "message scheduled", apiAns.Result.Message)
	require.Equal(t, "device", apiAns.Result.KbScheduled.HeldBy)
	items = list(r.alice)
	require.Len(t, items, 1)
	require.Equal(t, apiAns.Result.KbScheduled.ID, items[0].ID)
	kb(r.alice, "chat", "scheduled", "cancel", items[0].ID)

	// --- an exploding one: the lifetime starts at delivery ---

	dm := map[string]any{"kind": "adhoc", "value": r.aliceNm + "," + r.bobNm}
	def := map[string]any{"kind": "default"}
	var sch struct {
		Item schedRow `json:"item"`
	}
	explodeAt := time.Now().Add(6 * time.Second).UnixMilli()
	r.alice.ok("schedule_send", map[string]any{"team": dm, "app": 1, "channel": def,
		"body": "explodes after delivery", "send_at": explodeAt, "explode_after_s": 300}, &sch)
	require.Equal(t, "scheduled", sch.Item.State)
	waitRead(r.bob, toAlice, "explodes after delivery", 40*time.Second)
	type threadRow struct {
		Body       string `json:"body"`
		InsertTime int64  `json:"insert_time"`
		ExplodesAt int64  `json:"explodes_at"`
	}
	var view struct {
		Messages []threadRow `json:"messages"`
	}
	r.bob.ok("get_thread_view", map[string]any{"team": dm, "app": 1, "channel": def, "before": 0, "num": 50}, &view)
	var exploding *threadRow
	for i := range view.Messages {
		if view.Messages[i].Body == "explodes after delivery" {
			exploding = &view.Messages[i]
		}
	}
	require.NotNil(t, exploding)
	t.Logf("scheduled for %d, taken by the server at %d, explodes at %d", explodeAt, exploding.InsertTime, exploding.ExplodesAt)
	require.Equal(t, exploding.InsertTime+300_000, exploding.ExplodesAt)
	require.GreaterOrEqual(t, exploding.InsertTime, explodeAt-2000, "it was delivered before its time")

	// --- its time passes while chatd is stopped: sent at start, late ---

	lateAt := time.Now().Add(5 * time.Second)
	kb(r.alice, "chat", "send", toBob, "--at", lateAt.Format(time.RFC3339), "written", "before", "the", "laptop", "closed")
	// chatd keeps a sent record for a day; only the new one is waiting.
	require.Len(t, list(r.alice), 1)
	r.alice.stop()
	// More than a minute after its time counts as late.
	wait := time.Until(lateAt.Add(65 * time.Second))
	t.Logf("alice's chatd is stopped for %.0f s, past the message's time", wait.Seconds())
	time.Sleep(wait)
	require.NotContains(t, read(r.bob, toAlice), "written before the laptop closed")
	r.alice = startChatdAt(t, r.aliceFlags, r.aliceDir)
	started := time.Now()
	got = waitRead(r.bob, toAlice, "written before the laptop closed", 60*time.Second)
	t.Logf("after the restart it arrived within %.1f s", time.Since(started).Seconds())
	require.Equal(t, 1, strings.Count(got, "written before the laptop closed"))
	var lateRow *schedRow
	rows = sent(r.alice)
	for i := range rows {
		if rows[i].SendAt == lateAt.Unix()*1000 {
			lateRow = &rows[i]
		}
	}
	t.Logf("list_scheduled include_sent after the restart: %+v", rows)
	require.NotNil(t, lateRow)
	require.Equal(t, "sent", lateRow.State)
	require.True(t, lateRow.Late, "a message sent more than a minute after its time is late")
	require.Empty(t, list(r.alice))
}
