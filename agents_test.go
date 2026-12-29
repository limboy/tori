package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestMentions(t *testing.T) {
	for _, c := range []struct {
		text string
		want []string
	}{
		{"@pi what is this?", []string{"pi"}},
		{"ask @Pi and @writer, then @pi again", []string{"pi", "writer"}},
		{"(@pi) and @coder- @PI_ @pi", []string{"pi", "coder-", "pi_"}},
		{"@" + strings.Repeat("a", 33), nil},
		{"mail me@pi.dev or see https://x.com/@pi", nil},
		{"`@pi` is code\n```\n@writer\n```\nbut @coder isn't", []string{"coder"}},
		{"line one\n@pi on line two", []string{"pi"}},
		{"no mention @ all", nil},
	} {
		if got := mentions(c.text); !slices.Equal(got, c.want) {
			t.Errorf("mentions(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}

func TestCleanAgent(t *testing.T) {
	got, err := cleanAgent(AgentConfig{Name: " @Writer ", Tools: "read, bash read", Thinking: "High", Description: "  writes \n things "})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "writer" || got.Tools != "read,bash" || got.Thinking != "high" || got.Description != "writes things" {
		t.Fatalf("cleanAgent = %+v", got)
	}
	for _, bad := range []AgentConfig{
		{Name: ""},
		{Name: "has space"},
		{Name: "-dash"},
		{Name: "ok", Thinking: "lots"},
		{Name: "ok", Model: "--tools"},
		{Name: "ok", Tools: "read;rm -rf"},
	} {
		if _, err := cleanAgent(bad); err == nil {
			t.Errorf("cleanAgent(%+v) accepted", bad)
		}
	}
}

func TestPiArgs(t *testing.T) {
	args := piArgs(AgentConfig{Name: "pi"}, "SYS", "-starts with a dash", []string{"/a b.png"})
	if !slices.Contains(args, "--no-tools") || args[len(args)-2] != "--" || args[len(args)-1] != "-starts with a dash" {
		t.Fatalf("args = %q", args)
	}
	if !slices.Contains(args, "@/a b.png") || slices.Contains(args, "--model") {
		t.Fatalf("args = %q", args)
	}
	args = piArgs(AgentConfig{Name: "x", Model: "sonnet", Thinking: "low", Tools: "read,bash"}, "SYS", "hi", nil)
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--model sonnet") || !strings.Contains(joined, "--thinking low") || !strings.Contains(joined, "--tools read,bash") {
		t.Fatalf("args = %q", args)
	}
	if args = piArgs(AgentConfig{Name: "x", Tools: "*"}, "SYS", "hi", nil); slices.Contains(args, "--tools") || slices.Contains(args, "--no-tools") {
		t.Fatalf("all tools: args = %q", args)
	}
}

func TestReadPi(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"session"}`,
		`{"type":"message_start","message":{"role":"user","content":[{"type":"text","text":"q"}]}}`,
		`{"type":"message_start","message":{"role":"assistant","content":[]}}`,
		`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"Let me "}}`,
		`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"look."}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"Let me look."},{"type":"toolCall"}],"stopReason":"toolUse"}}`,
		`{"type":"tool_execution_start","toolName":"bash"}`,
		`{"type":"tool_execution_end","toolName":"bash"}`,
		`{"type":"message_start","message":{"role":"assistant","content":[]}}`,
		`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"Found it."}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"Found it."}],"stopReason":"stop"}}`,
		`{"type":"agent_end","messages":[]}`,
		`not json`,
	}, "\n")
	var seen []string
	final, failure := readPi(strings.NewReader(stream), func(text, activity string) { seen = append(seen, text+"|"+activity) })
	if final != "Found it." || failure != "" {
		t.Fatalf("final = %q, failure = %q", final, failure)
	}
	if !slices.Contains(seen, "Let me look.|bash") || seen[len(seen)-1] != "Found it.|" {
		t.Fatalf("progress = %q", seen)
	}

	final, failure = readPi(strings.NewReader(`{"type":"message_end","message":{"role":"assistant","content":[],"stopReason":"error","errorMessage":"No API key"}}`), func(string, string) {})
	if final != "" || failure != "No API key" {
		t.Fatalf("final = %q, failure = %q", final, failure)
	}
}

// fakePi writes a pi that saves its arguments to args.txt beside it, then
// runs body, a shell script.
func fakePi(t *testing.T, body string) (path, argsFile string) {
	t.Helper()
	dir := t.TempDir()
	path = filepath.Join(dir, "pi")
	argsFile = filepath.Join(dir, "args.txt")
	script := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 9.9.9; exit 0; fi\nprintf '%s\\0' \"$@\" >> '" + argsFile + "'\necho \"TORI_LIBRARY=$TORI_LIBRARY\" >> '" + argsFile + "'\n" + body + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, argsFile
}

const answerHello = `echo '{"type":"message_start","message":{"role":"assistant","content":[]}}'
echo '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"Hello"}}'
echo '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"Hello from pi"}],"stopReason":"stop"}}'
echo '{"type":"agent_end","messages":[]}'`

func openAgents(t *testing.T, pi string) (*Agents, *Posts) {
	t.Helper()
	posts, _ := openTest(t)
	cfg := loadConfig(filepath.Join(t.TempDir(), "settings.json"))
	if err := cfg.update(func(c *configData) { c.PiPath = pi }); err != nil {
		t.Fatal(err)
	}
	a := NewAgents(posts.s, cfg)
	a.envOnce.Do(func() { a.env = os.Environ() })
	return a, posts
}

func addAgent(t *testing.T, a *Agents, name string) {
	t.Helper()
	if _, err := a.Save("", AgentConfig{Name: name}); err != nil {
		t.Fatal(err)
	}
}

// waitLimit is how long waitFor waits.
var waitLimit = 10 * time.Second

// waitFor polls until cond holds, for a few seconds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(waitLimit); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func repliesTo(t *testing.T, posts *Posts, id string) []Post {
	t.Helper()
	page, err := posts.List(Query{View: "thread:" + id, Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	var out []Post
	for _, p := range page.Posts {
		if p.ReplyTo == id {
			out = append(out, p)
		}
	}
	return out
}

func TestAgentReplies(t *testing.T) {
	pi, argsFile := fakePi(t, answerHello)
	a, posts := openAgents(t, pi)
	addAgent(t, a, "pi")
	if st := a.Pi(); st.Version != "9.9.9" || st.Setting == "" {
		t.Fatalf("Pi() = %+v", st)
	}
	post, err := posts.Create(NewPost{Body: "@pi what's a good name for a cat?", Tags: []string{"t_starter_ideas"}})
	if err != nil {
		t.Fatal(err)
	}
	var reply Post
	waitFor(t, "the reply", func() bool {
		if r := repliesTo(t, posts, post.ID); len(r) == 1 {
			reply = r[0]
			return true
		}
		return false
	})
	if reply.Author != "pi" || reply.Body != "Hello from pi" || !slices.Equal(reply.Tags, []string{"t_starter_ideas"}) {
		t.Fatalf("reply = %+v", reply)
	}
	waitFor(t, "the run to end", func() bool { return len(a.Runs()) == 0 })
	raw, _ := os.ReadFile(argsFile)
	args := string(raw)
	for _, want := range []string{"--mode\x00json", "--no-tools", "--no-session", "You are @pi", "what's a good name for a cat?", "TORI_LIBRARY=" + posts.s.dir} {
		if !strings.Contains(args, want) {
			t.Errorf("pi's arguments lack %q:\n%s", want, args)
		}
	}

	// Replying to the agent goes on with it, and it sees the conversation.
	os.Remove(argsFile)
	next, err := posts.Create(NewPost{Body: "and a dog?", ReplyTo: reply.ID})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the second reply", func() bool { return len(repliesTo(t, posts, next.ID)) == 1 })
	raw, _ = os.ReadFile(argsFile)
	if args := string(raw); !strings.Contains(args, "--- Me ·") || !strings.Contains(args, "--- @pi ·") || !strings.Contains(args, "and a dog?") {
		t.Fatalf("the second prompt lacks the conversation:\n%s", args)
	}

	// Agents' own posts and posts that mention no known agent start nothing.
	for _, body := range []string{"hi @nobody", "just a note"} {
		if _, err := posts.Create(NewPost{Body: body}); err != nil {
			t.Fatal(err)
		}
	}
	a.onPost(Post{Body: "@pi loop?", Author: "pi"})
	if runs := a.Runs(); len(runs) != 0 {
		t.Fatalf("runs = %+v", runs)
	}
}

func TestAgentFailureRetryAndStop(t *testing.T) {
	pi, _ := fakePi(t, `echo "No API key for provider" >&2; exit 1`)
	a, posts := openAgents(t, pi)
	addAgent(t, a, "pi")
	post, _ := posts.Create(NewPost{Body: "@pi hi"})
	waitFor(t, "the failure", func() bool {
		r := a.Runs()
		return len(r) == 1 && r[0].State == "failed"
	})
	if r := a.Runs()[0]; !strings.Contains(r.Error, "No API key") || r.ID != post.ID+":pi" {
		t.Fatalf("run = %+v", r)
	}
	if len(repliesTo(t, posts, post.ID)) != 0 {
		t.Fatal("a failed run replied")
	}

	// Retry runs it again, now with a pi that answers.
	good, _ := fakePi(t, answerHello)
	a.cfg.update(func(c *configData) { c.PiPath = good })
	if err := a.Retry(post.ID + ":pi"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the retried reply", func() bool { return len(repliesTo(t, posts, post.ID)) == 1 })

	// Stop ends a run that is writing, and nothing is posted.
	slow, _ := fakePi(t, `sleep 30; `+answerHello)
	a.cfg.update(func(c *configData) { c.PiPath = slow })
	other, _ := posts.Create(NewPost{Body: "@pi slowly"})
	waitFor(t, "the run", func() bool { return len(a.Runs()) == 1 })
	start := time.Now()
	a.Stop(other.ID + ":pi")
	if len(a.Runs()) != 0 {
		t.Fatal("stopped run still listed")
	}
	time.Sleep(200 * time.Millisecond)
	if len(repliesTo(t, posts, other.ID)) != 0 || time.Since(start) > 5*time.Second {
		t.Fatal("a stopped run replied")
	}
}

func TestAgentLongReplyIsAttached(t *testing.T) {
	long := strings.Repeat("word ", 3000)
	pi, _ := fakePi(t, strings.Replace(answerHello, "Hello from pi", long, 1))
	a, posts := openAgents(t, pi)
	addAgent(t, a, "pi")
	post, err := posts.Create(NewPost{Body: "@pi write a lot"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the full reply", func() bool { return len(a.Runs()) == 0 })
	replies := repliesTo(t, posts, post.ID)
	if len(replies) != 1 {
		t.Fatalf("got %d replies", len(replies))
	}
	reply := replies[0]
	if len([]rune(reply.Body)) > maxBody || len(reply.Attachments) != 1 || reply.Attachments[0].Text != strings.TrimSpace(long) {
		t.Fatalf("reply body %d runes, attachments %+v", len([]rune(reply.Body)), len(reply.Attachments))
	}
}

func TestNoAgentsUntilAdded(t *testing.T) {
	pi, _ := fakePi(t, answerHello)
	a, posts := openAgents(t, pi)
	// The page expects a list, not null.
	if list := a.List(); list == nil || len(list) != 0 {
		t.Fatalf("list = %+v", list)
	}
	if _, err := posts.Create(NewPost{Body: "@pi hi"}); err != nil {
		t.Fatal(err)
	}
	if runs := a.Runs(); len(runs) != 0 {
		t.Fatalf("runs = %+v", runs)
	}
}

func TestSaveAgents(t *testing.T) {
	a, _ := openAgents(t, "")
	addAgent(t, a, "pi")
	list, err := a.Save("", AgentConfig{Name: "Critic", Prompt: "Poke holes."})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "critic" || list[1].Name != "pi" {
		t.Fatalf("list = %+v", list)
	}
	if _, err := a.Save("", AgentConfig{Name: "critic"}); err == nil {
		t.Fatal("a second critic was saved")
	}
	if _, err := a.Save("critic", AgentConfig{Name: "pi"}); err == nil {
		t.Fatal("critic took @pi's name")
	}
	// Renaming keeps one agent, whatever its name.
	if list, _ = a.Save("pi", AgentConfig{Name: "writer", Model: "sonnet"}); len(list) != 2 || list[1].Name != "writer" || list[1].Model != "sonnet" {
		t.Fatalf("after rename = %+v", list)
	}
	if list, _ = a.Delete("writer"); len(list) != 1 || list[0].Name != "critic" {
		t.Fatalf("after delete = %+v", list)
	}
	if _, ok := a.agent("writer"); ok {
		t.Fatal("writer is still there")
	}
}

func TestAgentPromptTrimsLongThreads(t *testing.T) {
	var chain []Post
	for i := range 30 {
		chain = append(chain, Post{ID: "p_" + strings.Repeat("x", i+1), Body: strings.Repeat("long text ", 2000), CreatedAt: int64(i)})
	}
	chain[len(chain)-1].Body = "the last question"
	prompt, _ := agentPrompt(chain, "pi", "/files")
	if len(prompt) > maxPrompt+2000 {
		t.Fatalf("prompt is %d bytes", len(prompt))
	}
	if !strings.Contains(prompt, "the last question") || !strings.Contains(prompt, "tori://post/p_x\n") {
		t.Fatal("the first and last posts must stay")
	}
}

func TestAuthorMigrationFromV7(t *testing.T) {
	posts, _ := openTest(t)
	post, err := posts.Create(NewPost{Body: "written before agents"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := posts.s.db.Exec(`ALTER TABLE posts DROP COLUMN author; PRAGMA user_version = 7`); err != nil {
		t.Fatal(err)
	}
	dir := posts.s.dir
	posts.s.Close()
	upgraded, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	got, err := upgraded.livePost(post.ID)
	if err != nil || got.Author != "" || got.Body != "written before agents" {
		t.Fatalf("after upgrade = %+v, %v", got, err)
	}
}

func TestSetPiPath(t *testing.T) {
	pi, _ := fakePi(t, answerHello)
	a, _ := openAgents(t, "")
	// A folder with pi in it means that pi.
	st, err := a.SetPiPath("  " + filepath.Dir(pi) + " ")
	if err != nil || st.Version != "9.9.9" || st.Setting != tilde(pi) || a.cfg.get().PiPath != pi {
		t.Fatalf("SetPiPath = %+v, %v", st, err)
	}
	for _, bad := range []string{"relative/pi", filepath.Join(t.TempDir(), "missing"), t.TempDir()} {
		if _, err := a.SetPiPath(bad); err == nil {
			t.Errorf("SetPiPath(%q) accepted", bad)
		}
	}
	notProgram := filepath.Join(t.TempDir(), "pi")
	os.WriteFile(notProgram, []byte("x"), 0o644)
	if _, err := a.SetPiPath(notProgram); err == nil {
		t.Error("a file that isn't a program was accepted")
	}
	if a.cfg.get().PiPath != pi {
		t.Fatal("a rejected path replaced the setting")
	}
	// Empty finds pi again; the path found is there either way.
	t.Setenv("PATH", filepath.Dir(pi)+string(filepath.ListSeparator)+os.Getenv("PATH"))
	a.env = setEnv(a.env, "PATH", os.Getenv("PATH"))
	if st, _ = a.SetPiPath("/bin/sh"); st.Found != tilde(pi) || st.Setting != "/bin/sh" {
		t.Fatalf("with a setting = %+v", st)
	}
	if st, _ = a.SetPiPath(""); st.Setting != "" || a.cfg.get().PiPath != "" || st.Path != tilde(pi) {
		t.Fatalf("cleared = %+v", st)
	}
}

func TestThinkingLevels(t *testing.T) {
	for _, c := range []struct {
		json string
		want string
	}{
		{`{"reasoning":false}`, "off"},
		{`{"reasoning":true}`, "off,minimal,low,medium,high"},
		{`{"reasoning":true,"thinkingLevelMap":{"minimal":null,"low":"low","medium":null,"high":"high","max":"max"}}`, "off,low,high,max"},
		{`{"reasoning":true,"thinkingLevelMap":{"off":null,"minimal":"low","xhigh":"xhigh","max":"max"}}`, "minimal,low,medium,high,xhigh,max"},
	} {
		var m piModel
		if err := json.Unmarshal([]byte(c.json), &m); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(m.thinkingLevels(), ","); got != c.want {
			t.Errorf("%s: levels = %s, want %s", c.json, got, c.want)
		}
	}
}

func TestModels(t *testing.T) {
	pi, argsFile := fakePi(t, `cat > /dev/null
echo '{"type":"response","id":"models","command":"get_available_models","success":true,"data":{"models":[{"id":"flash","name":"Flash","provider":"deepseek","reasoning":true,"thinkingLevelMap":{"minimal":null,"max":"max"}},{"id":"tiny","provider":"local","reasoning":false}]}}'
echo '{"type":"response","id":"state","command":"get_state","success":true,"data":{"model":{"id":"flash","provider":"deepseek"},"thinkingLevel":"high"}}'`)
	a, _ := openAgents(t, pi)
	ms, err := a.Models(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms.Models) != 2 || ms.Default != "deepseek/flash" || ms.DefaultThinking != "high" {
		t.Fatalf("models = %+v", ms)
	}
	if m := ms.Models[0]; m.ID != "deepseek/flash" || m.Name != "Flash" || strings.Join(m.Thinking, ",") != "off,low,medium,high,max" {
		t.Fatalf("flash = %+v", m)
	}
	if m := ms.Models[1]; m.Name != "tiny" || strings.Join(m.Thinking, ",") != "off" {
		t.Fatalf("tiny = %+v", m)
	}
	raw, _ := os.ReadFile(argsFile)
	if !strings.Contains(string(raw), "--mode\x00rpc") {
		t.Fatalf("args = %q", raw)
	}
	// Asked once, then cached until refreshed.
	os.Remove(argsFile)
	a.Models(false)
	if _, err := os.Stat(argsFile); err == nil {
		t.Fatal("pi was asked again")
	}
	a.Models(true)
	if _, err := os.Stat(argsFile); err != nil {
		t.Fatal("refresh didn't ask pi")
	}

	broken, _ := fakePi(t, `cat > /dev/null; echo "boom" >&2; exit 1`)
	a.cfg.update(func(c *configData) { c.PiPath = broken })
	if _, err := a.Models(false); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}
}

func TestPromptWithOversizedLastAttachment(t *testing.T) {
	chain := []Post{
		{ID: "p_first", Body: "First post"},
		{ID: "p_second", Body: "Middle post"},
		{ID: "p_third", Body: "Another middle post"},
		{ID: "p_last", Body: "@pi summarize", Attachments: []Attachment{
			{Kind: KindText, Text: strings.Repeat("文", maxPrompt)},
		}},
	}
	done := make(chan string, 1)
	go func() {
		prompt, _ := agentPrompt(chain, "pi", "/files")
		done <- prompt
	}()
	select {
	case prompt := <-done:
		if !utf8.ValidString(prompt) || len(prompt) > maxPrompt+500 || strings.Count(prompt, "[Earlier posts") != 1 ||
			!strings.Contains(prompt, "First post") || !strings.Contains(prompt, "@pi summarize") ||
			strings.Contains(prompt, "p_second") || strings.Contains(prompt, "p_third") {
			t.Fatalf("unexpected trimmed prompt (%d bytes)", len(prompt))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("trimming the last attachment did not finish")
	}
}

func TestAgentOnlyPublishesCompletedAnswers(t *testing.T) {
	const tool = `echo '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"Let me look."}],"stopReason":"toolUse"}}'`
	const failed = `echo '{"type":"message_end","message":{"role":"assistant","content":[],"stopReason":"error","errorMessage":"API unavailable"}}'`
	for _, tc := range []struct{ name, script, want string }{
		{"error after tool", tool + "\n" + failed + "\nexit 1", "API unavailable"},
		{"unfinished tool", tool, "no answer"},
		{"partial answer", `echo '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"Only part"}],"stopReason":"aborted"}}'`, "aborted"},
		{"process failed", answerHello + "\necho 'process failed' >&2; exit 1", "process failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pi, _ := fakePi(t, tc.script)
			a, posts := openAgents(t, pi)
			addAgent(t, a, "pi")
			post, err := posts.Create(NewPost{Body: "@pi hi"})
			if err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the run to finish", func() bool {
				runs := a.Runs()
				return len(runs) == 0 || runs[0].State == "failed"
			})
			if runs := a.Runs(); len(runs) != 1 || !strings.Contains(runs[0].Error, tc.want) {
				t.Fatalf("wanted failure %q, got %+v", tc.want, runs)
			}
			if len(repliesTo(t, posts, post.ID)) != 0 {
				t.Fatal("published an incomplete answer")
			}
		})
	}
}

func TestAgentNameRoundTrip(t *testing.T) {
	pi, _ := fakePi(t, answerHello)
	a, posts := openAgents(t, pi)
	for _, name := range []string{"pi_", "pi-", strings.Repeat("x", 32)} {
		if _, err := a.Save("", AgentConfig{Name: name}); err != nil {
			t.Fatal(err)
		}
		post, err := posts.Create(NewPost{Body: "@" + name + " hi"})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "reply by "+name, func() bool { return len(a.Runs()) == 0 })
		if got := repliesTo(t, posts, post.ID); len(got) != 1 || got[0].Author != name {
			t.Fatalf("@%s got replies %+v", name, got)
		}
	}
}

func TestAgentSwitchLibraries(t *testing.T) {
	ready := filepath.Join(t.TempDir(), "ready")
	pi, args := fakePi(t, "while [ ! -f '"+ready+"' ]; do sleep 0.05; done\n"+answerHello)
	a, posts := openAgents(t, pi)
	addAgent(t, a, "pi")
	post, err := posts.Create(NewPost{Body: "@pi private question"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "pi to start", func() bool { _, err := os.Stat(args); return err == nil })
	// An independent copy has the same device and post IDs.
	other := t.TempDir()
	if _, err := posts.s.db.Exec("VACUUM INTO ?", filepath.Join(other, "tori.db")); err != nil {
		t.Fatal(err)
	}
	if err := posts.s.relocate(other, false); err != nil {
		t.Fatal(err)
	}
	if runs := a.Runs(); len(runs) != 0 {
		t.Fatalf("runs leaked across libraries: %+v", runs)
	}
	if err := os.WriteFile(ready, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got := repliesTo(t, posts, post.ID); len(got) != 0 {
		t.Fatal("the previous library's reply was published here")
	}
	// The new library can start a fresh run with the very same ID.
	if err := a.Ask(post.ID, "pi"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the new library's reply", func() bool { return len(a.Runs()) == 0 })
	if got := repliesTo(t, posts, post.ID); len(got) != 1 {
		t.Fatalf("got %d replies in new library", len(got))
	}
}

func TestAgentStopWhilePublishing(t *testing.T) {
	a, posts := openAgents(t, "")
	post, err := posts.Create(NewPost{Body: "question"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &agentRun{AgentRun: AgentRun{ID: post.ID + ":pi", Agent: "pi", Post: post.ID, State: "running"}, cancel: cancel}
	a.runs[r.ID], a.order = r, []string{r.ID}
	// Hold the store's only connection until publication is waiting for it.
	db := posts.s.db
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	before := db.Stats().WaitCount
	done := make(chan error, 1)
	go func() { done <- a.reply(ctx, r, post, strings.Repeat("x", maxBody+1)) }()
	waitFor(t, "publication to wait on SQLite", func() bool { return db.Stats().WaitCount > before })
	a.Stop(r.ID)
	select {
	case err := <-done:
		if err != context.Canceled {
			t.Fatalf("reply returned %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Stop did not cancel the pending transaction")
	}
	conn.Close()
	if len(repliesTo(t, posts, post.ID)) != 0 {
		t.Fatal("published after Stop")
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM attachments").Scan(&count); err != nil || count != 0 {
		t.Fatalf("left %d attachments after Stop: %v", count, err)
	}
}
