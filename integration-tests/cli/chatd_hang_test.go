//go:build chatfoks

// Copyright (c) 2025 ne43, Inc.
// Licensed under the MIT License. See LICENSE in the project root for details.

// This file lives only in the ephb/go-foks fork, for the chat-foks repo: a
// server that accepts connections and never answers (chat-foks
// docs/notes/31-offline-send.md). The test server's database is a Docker
// container; pausing it makes every call to the server hang. A message
// sent then must be queued, show as pending, and reach the other side once
// after the container runs again.
//
//	CHATD_TEST_BIN=<chatd.exe> go test -tags chatfoks \
//	    ./integration-tests/cli -run TestChatdV3HangingServer -timeout 20m
//
// It needs the docker command and takes a few minutes: chatd's poll loop
// only says "offline" once its own deadlines have passed.

package cli

import (
	"encoding/json"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/foks-proj/go-foks/integration-tests/common"
	"github.com/stretchr/testify/require"
)

// testDBContainers is the database container this test process started
// (integration-tests/common launchDatabase).
func testDBContainers(t *testing.T) []string {
	t.Helper()
	id := common.DBContainerID()
	require.NotEmpty(t, id, "the test database's container is not known")
	return []string{id}
}

func dockerDo(t *testing.T, verb string, ids []string) {
	t.Helper()
	out, err := exec.Command("docker", append([]string{verb}, ids...)...).CombinedOutput()
	require.NoError(t, err, "docker %s: %s", verb, out)
}

type hangConnectivity struct {
	Online bool `json:"online"`
	Error  *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// waitConnectivity waits for a connectivity event that says online (or
// not), and returns it with how long that took.
func waitConnectivity(t *testing.T, c *chatdClient, online bool, timeout time.Duration) (hangConnectivity, time.Duration) {
	t.Helper()
	start := time.Now()
	for {
		left := timeout - time.Since(start)
		require.Greater(t, left, time.Duration(0), "no connectivity event with online=%v within %v", online, timeout)
		f := c.event("connectivity", left)
		var d hangConnectivity
		require.NoError(t, json.Unmarshal(f.Data, &d), "%s", f.Data)
		if d.Online == online {
			return d, time.Since(start)
		}
	}
}

type hangSendRes struct {
	Outcome string `json:"outcome"`
	MsgID   string `json:"msg_id"`
}

type hangThread struct {
	Messages []m3Msg `json:"messages"`
	Pending  []struct {
		MsgID string `json:"msg_id"`
		Body  string `json:"body"`
		Typ   string `json:"typ"`
		State string `json:"state"`
	} `json:"pending"`
	Stale bool `json:"stale"`
}

func TestChatdV3HangingServer(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("needs the docker command to pause the test database")
	}
	r := newM3Rig(t)
	var stopPoke sync.Once
	defer stopPoke.Do(r.close)
	defChan := map[string]any{"kind": "default"}

	teamNm := "Hg_" + r.rnd
	var created struct {
		Team map[string]any `json:"team"`
	}
	r.alice.ok("create_team", map[string]any{"name": teamNm}, &created)
	team := created.Team
	merklePoke(t)
	r.admitBob(t, team)
	send := func(body string) map[string]any {
		return map[string]any{"team": team, "app": 1, "channel": defChan, "body": body}
	}
	var first struct {
		Outcome string `json:"outcome"`
	}
	r.alice.ok("send", send("before the hang"), &first)
	require.Equal(t, "acked", first.Outcome)
	isTeam := func(row m3InboxRow) bool { return strings.EqualFold(row.TeamName, teamNm) }
	waitInbox(t, r.bob, "the team's channel", isTeam)
	waitInbox(t, r.alice, "the team's channel", isTeam)
	var target string
	for _, m := range threadMsgs(r.alice, team, defChan) {
		if m.Body == "before the hang" {
			target = m.MsgID
		}
	}
	require.NotEmpty(t, target)
	require.Len(t, threadMsgs(r.bob, team, defChan), len(threadMsgs(r.alice, team, defChan)))
	// Both poll loops on their long-polls; nothing of the test touches
	// the database from here until it runs again.
	time.Sleep(time.Second)
	stopPoke.Do(r.close)
	r.alice.drainEvents()
	r.bob.drainEvents()

	ids := testDBContainers(t)
	dockerDo(t, "pause", ids)
	paused := true
	unpause := func() {
		if paused {
			paused = false
			dockerDo(t, "unpause", ids)
		}
	}
	defer unpause()
	pausedAt := time.Now()

	// 1. chatd does not know yet. The send must not be lost: each call to
	// the server gives up by itself and the message lands in the outbox.
	start := time.Now()
	var early hangSendRes
	r.alice.ok("send", send("sent while it hangs"), &early)
	t.Logf("send before chatd knows: %s after %v", early.Outcome, time.Since(start))
	require.Equal(t, "queued", early.Outcome)
	require.NotEmpty(t, early.MsgID)

	// 2. The poll loop says so.
	d, _ := waitConnectivity(t, r.alice, false, 5*time.Minute)
	require.NotNil(t, d.Error)
	t.Logf("offline %v after the pause: %s: %s", time.Since(pausedAt), d.Error.Code, d.Error.Message)

	// 3. Known away: sends of every kind are queued in seconds.
	timed := func(what, op string, params map[string]any, out any) {
		t.Helper()
		start := time.Now()
		r.alice.ok(op, params, out)
		took := time.Since(start)
		t.Logf("%s while away: %v", what, took)
		require.Less(t, took, 30*time.Second, what)
	}
	var late, reaction, edit hangSendRes
	timed("send", "send", send("sent while away"), &late)
	require.Equal(t, "queued", late.Outcome)
	timed("react", "react", map[string]any{"team": team, "app": 1, "channel": defChan,
		"target": target, "emoji": "👍"}, &reaction)
	require.Equal(t, "queued", reaction.Outcome)
	timed("edit", "edit", map[string]any{"team": team, "app": 1, "channel": defChan,
		"target": target, "body": "before the hang (edited)"}, &edit)
	require.Equal(t, "queued", edit.Outcome)

	// The thread is the cached one with the queued rows as pending, and
	// the other reads answer too.
	var view hangThread
	timed("get_thread_view", "get_thread_view", map[string]any{"team": team, "app": 1,
		"channel": defChan, "before": 0, "num": 50}, &view)
	require.True(t, view.Stale)
	pending := map[string]string{}
	for _, p := range view.Pending {
		pending[p.Body] = p.State
	}
	require.Equal(t, "queued", pending["sent while it hangs"], "%+v", view.Pending)
	require.Equal(t, "queued", pending["sent while away"], "%+v", view.Pending)
	for _, m := range view.Messages {
		require.NotContains(t, m.Body, "sent while", "nothing is shown as sent")
	}
	timed("inbox_view", "inbox_view", map[string]any{"app": 1, "local_only": true}, nil)
	// list_teams has nothing to fall back on: it says so, but soon.
	start = time.Now()
	f := r.alice.call("list_teams", nil)
	t.Logf("list_teams while away: ok=%v after %v", f.OK, time.Since(start))
	require.Less(t, time.Since(start), 30*time.Second)
	if !f.OK {
		require.Equal(t, "transport", f.Error.Code, "%+v", f.Error)
	}
	var outbox struct {
		Rows []struct {
			MsgID string `json:"msg_id"`
			State string `json:"state"`
		} `json:"rows"`
	}
	timed("list_outbox", "list_outbox", nil, &outbox)
	require.Len(t, outbox.Rows, 4)
	for _, row := range outbox.Rows {
		require.Equal(t, "queued", row.State)
	}

	// 4. The server answers again: the loop drains the outbox.
	r.alice.drainEvents()
	unpause()
	backAt := time.Now()
	waitConnectivity(t, r.alice, true, 3*time.Minute)
	t.Logf("online %v after the unpause", time.Since(backAt))
	deadline := time.Now().Add(time.Minute)
	for {
		r.alice.ok("list_outbox", nil, &outbox)
		if len(outbox.Rows) == 0 {
			break
		}
		require.True(t, time.Now().Before(deadline), "the outbox did not drain: %+v", outbox.Rows)
		time.Sleep(300 * time.Millisecond)
	}
	t.Logf("outbox empty %v after the unpause", time.Since(backAt))

	// bob has each message once, in the order sent, and the edit and the
	// reaction.
	count := func(c *chatdClient) (map[string]int, []string) {
		n := map[string]int{}
		msgs := threadMsgs(c, team, defChan)
		sort.Slice(msgs, func(i, j int) bool { return msgs[i].Seq < msgs[j].Seq })
		var order []string
		for _, m := range msgs {
			if m.Typ == "basic" {
				n[m.Body]++
				order = append(order, m.Body)
			} else {
				n[m.Typ]++
			}
		}
		return n, order
	}
	deadline = time.Now().Add(time.Minute)
	var got map[string]int
	var order []string
	for {
		got, order = count(r.bob)
		if got["sent while away"] > 0 && got["edit"] > 0 && got["reactji"] > 0 {
			break
		}
		require.True(t, time.Now().Before(deadline), "bob never got the queued messages: %v", got)
		time.Sleep(300 * time.Millisecond)
	}
	require.Equal(t, 1, got["sent while it hangs"], "%v", got)
	require.Equal(t, 1, got["sent while away"], "%v", got)
	require.Equal(t, 1, got["edit"], "%v", got)
	require.Equal(t, 1, got["reactji"], "%v", got)
	var sentOrder []string
	for _, body := range order {
		if strings.HasPrefix(body, "sent while") {
			sentOrder = append(sentOrder, body)
		}
	}
	require.Equal(t, []string{"sent while it hangs", "sent while away"}, sentOrder)

	// alice's own view: delivered, nothing pending, not stale.
	r.alice.ok("get_thread_view", map[string]any{"team": team, "app": 1,
		"channel": defChan, "before": 0, "num": 50}, &view)
	require.False(t, view.Stale)
	require.Empty(t, view.Pending)
	aliceGot, _ := count(r.alice)
	require.Equal(t, 1, aliceGot["sent while it hangs"], "%v", aliceGot)
	require.Equal(t, 1, aliceGot["sent while away"], "%v", aliceGot)
}
