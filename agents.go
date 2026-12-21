package main

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

// Agents answer posts. Mention one, @name, in a post or a reply and Tori
// runs pi, the coding agent (https://pi.dev), as that agent with the
// conversation so far, then posts what it says as a reply. Replying to an
// agent's reply carries the conversation on with it, no mention needed.
//
// Every agent is pi with settings of its own: a model, a thinking level, the
// tools it may use and instructions of its own. The built-in @pi is pi as
// the user set it up, without tools; an agent named pi replaces it.

// AgentConfig is an agent as settings.json keeps it.
type AgentConfig struct {
	// Name is what posts mention, @name: lowercase letters, digits, - and _.
	Name        string `json:"name"`
	Avatar      string `json:"avatar,omitempty"`
	Description string `json:"description,omitempty"`
	// Model is a pi model pattern, "provider/id" or a fuzzy name; "" uses
	// pi's default model.
	Model string `json:"model,omitempty"`
	// Thinking is pi's thinking level: off, minimal, low, medium, high,
	// xhigh or max; "" uses pi's default.
	Thinking string `json:"thinking,omitempty"`
	// Tools are the pi tools it may use, comma-separated, "*" for all of
	// pi's own, or "" for none: it can only answer from the conversation.
	Tools string `json:"tools,omitempty"`
	// Prompt is its instructions, added to Tori's own.
	Prompt string `json:"prompt,omitempty"`
}

// Agent is an agent as the page shows it.
type Agent struct {
	AgentConfig
	// BuiltIn marks @pi; Custom tells it was changed and can be reset.
	BuiltIn bool `json:"builtIn,omitempty"`
	Custom  bool `json:"custom,omitempty"`
}

// AgentRun is an agent writing a reply, or one that couldn't.
type AgentRun struct {
	// ID is the post and the agent, "<post ID>:<agent>".
	ID    string `json:"id"`
	Post  string `json:"post"`
	Agent string `json:"agent"`
	// State is "running" or "failed".
	State string `json:"state"`
	// Text is what it has written so far.
	Text string `json:"text,omitempty"`
	// Activity is the tool it is using, if any.
	Activity  string `json:"activity,omitempty"`
	Error     string `json:"error,omitempty"`
	StartedAt int64  `json:"startedAt"`
}

// PiStatus says where pi is and which version it is.
type PiStatus struct {
	// Path is pi's executable, with ~ for the home folder; "" when not found.
	Path    string `json:"path"`
	Version string `json:"version,omitempty"`
	// Setting is the path the user entered, or "" when Tori finds pi.
	Setting string `json:"setting"`
	// Found is where Tori finds pi by itself, which an empty setting uses;
	// "" when it can't.
	Found string `json:"found"`
	Error string `json:"error,omitempty"`
}

// PiModel is a model pi can use.
type PiModel struct {
	// ID is "provider/id", as pi --model takes it.
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Name     string `json:"name"`
	// Thinking are the thinking levels it supports: only "off" for a model
	// that doesn't think.
	Thinking []string `json:"thinking"`
}

// PiModels are the models pi can use, with the API keys and logins it has,
// and the model and thinking level it uses when an agent names none.
type PiModels struct {
	Models          []PiModel `json:"models"`
	Default         string    `json:"default,omitempty"`
	DefaultThinking string    `json:"defaultThinking,omitempty"`
}

// AgentsChanged is broadcast when an agent is added, changed or removed.
var AgentsChanged = mygo.NewEvent[[]Agent]("tori:agents")

// AgentRunsChanged is broadcast as agents start, write, finish and fail.
var AgentRunsChanged = mygo.NewEvent[[]AgentRun]("tori:agent-runs")

// builtinAgent is @pi when the user hasn't changed it.
var builtinAgent = AgentConfig{Name: "pi", Description: "Pi with your own pi settings"}

var (
	agentNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	// mentionRe finds @name where it starts a word, so me@pi.dev isn't one.
	mentionRe     = regexp.MustCompile(`(?:^|[^\w@./\\-])@([a-zA-Z0-9][a-zA-Z0-9_-]*)`)
	codeBlockRe   = regexp.MustCompile("(?s)```.*?(```|$)")
	codeSpanRe    = regexp.MustCompile("`[^`\n]+`")
	toolRe        = regexp.MustCompile(`^[+-]?[\w.*:-]+$`)
	plainArgRe    = regexp.MustCompile(`^[\w@%+=:,./-]+$`)
	thinkingLevel = []string{"", "off", "minimal", "low", "medium", "high", "xhigh", "max"}
)

const (
	agentTimeout = 15 * time.Minute
	// maxPrompt bounds the conversation an agent is shown, in bytes.
	maxPrompt = 120000
	// maxThread is how many posts up the thread an agent reads.
	maxThread = 40
)

// mentions returns the names a text mentions, @name, lowercased, each once,
// in the order it first names them. Code doesn't mention anyone.
func mentions(text string) []string {
	text = codeSpanRe.ReplaceAllString(codeBlockRe.ReplaceAllString(text, " "), " ")
	var out []string
	for _, m := range mentionRe.FindAllStringSubmatch(text, -1) {
		name := strings.ToLower(m[1])
		if agentNameRe.MatchString(name) && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// cleanAgent checks an agent's settings and tidies them.
func cleanAgent(in AgentConfig) (AgentConfig, error) {
	if err := checkAvatar(in.Avatar); err != nil {
		return in, err
	}
	in.Name = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(in.Name), "@"))
	in.Description = strings.Join(strings.Fields(in.Description), " ")
	in.Model = strings.TrimSpace(in.Model)
	in.Thinking = strings.ToLower(strings.TrimSpace(in.Thinking))
	in.Prompt = strings.TrimSpace(in.Prompt)
	var tools []string
	for _, t := range strings.FieldsFunc(in.Tools, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		if !slices.Contains(tools, t) {
			tools = append(tools, t)
		}
	}
	in.Tools = strings.Join(tools, ",")
	switch {
	case in.Name == "":
		return in, errors.New("an agent needs a name")
	case !agentNameRe.MatchString(in.Name):
		return in, errors.New("names are up to 32 lowercase letters, digits, - and _, starting with a letter or digit")
	case !slices.Contains(thinkingLevel, in.Thinking):
		return in, fmt.Errorf("unknown thinking level %q", in.Thinking)
	case strings.HasPrefix(in.Model, "-"):
		return in, errors.New("that isn't a model")
	case utf8.RuneCountInString(in.Description) > 200:
		return in, errors.New("descriptions are 200 characters at most")
	case utf8.RuneCountInString(in.Prompt) > 20000:
		return in, errors.New("instructions are 20,000 characters at most")
	}
	for _, t := range tools {
		if !toolRe.MatchString(t) {
			return in, fmt.Errorf("%q isn't a tool name", t)
		}
	}
	return in, nil
}

// ---- The service ----

// Agents runs the agents posts mention, and keeps their settings.
type Agents struct {
	s   *Store
	cfg *config

	mu   sync.Mutex
	runs map[string]*agentRun
	// order is the runs' IDs, oldest first.
	order []string
	// queued tells that a broadcast of the runs is on its way.
	queued bool

	envOnce sync.Once
	env     []string

	piMu      sync.Mutex
	piVersion map[string]string
	piModels  map[string]PiModels
}

type agentRun struct {
	AgentRun
	cancel context.CancelFunc
}

// NewAgents enables automatic replies for this store. The CLI never calls it.
func NewAgents(s *Store, cfg *config) *Agents {
	s.agents = &Agents{s: s, cfg: cfg, runs: map[string]*agentRun{}, piVersion: map[string]string{}, piModels: map[string]PiModels{}}
	return s.agents
}

// List returns every agent: @pi first, then the user's, by name.
func (a *Agents) List() []Agent {
	saved := a.cfg.get().Agents
	out := []Agent{{AgentConfig: builtinAgent, BuiltIn: true}}
	for _, c := range saved {
		if c.Name == builtinAgent.Name {
			out[0] = Agent{AgentConfig: c, BuiltIn: true, Custom: true}
		} else {
			out = append(out, Agent{AgentConfig: c})
		}
	}
	slices.SortStableFunc(out[1:], func(x, y Agent) int { return strings.Compare(x.Name, y.Name) })
	return out
}

// agent finds an agent by name, @pi among them.
func (a *Agents) agent(name string) (AgentConfig, bool) {
	for _, x := range a.List() {
		if x.Name == name {
			return x.AgentConfig, true
		}
	}
	return AgentConfig{}, false
}

// Save adds an agent, or changes the one named previous, which may rename
// it. Saving @pi keeps the user's version of it.
func (a *Agents) Save(previous string, in AgentConfig) ([]Agent, error) {
	in, err := cleanAgent(in)
	if err != nil {
		return nil, err
	}
	if previous == builtinAgent.Name && in.Name != builtinAgent.Name {
		return nil, errors.New("@pi can't be renamed; add an agent of your own instead")
	}
	var conflict error
	err = a.cfg.update(func(c *configData) {
		list := slices.Clone(c.Agents)
		at := slices.IndexFunc(list, func(x AgentConfig) bool { return x.Name == previous })
		taken := slices.IndexFunc(list, func(x AgentConfig) bool { return x.Name == in.Name })
		if taken >= 0 && taken != at || previous != in.Name && in.Name == builtinAgent.Name {
			conflict = fmt.Errorf("there's already an agent named @%s", in.Name)
			return
		}
		if at >= 0 {
			list[at] = in
		} else {
			list = append(list, in)
		}
		c.Agents = list
	})
	if err == nil {
		err = conflict
	}
	if err != nil {
		return nil, err
	}
	list := a.List()
	AgentsChanged.Broadcast(list)
	onLocalChange()
	return list, nil
}

// Delete removes an agent; deleting @pi puts the built-in one back.
func (a *Agents) Delete(name string) ([]Agent, error) {
	err := a.cfg.update(func(c *configData) {
		c.Agents = slices.DeleteFunc(slices.Clone(c.Agents), func(x AgentConfig) bool { return x.Name == name })
	})
	if err != nil {
		return nil, err
	}
	list := a.List()
	AgentsChanged.Broadcast(list)
	onLocalChange()
	return list, nil
}

// Runs returns the agents writing replies, and those that couldn't.
func (a *Agents) Runs() []AgentRun {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.runList()
}

func (a *Agents) runList() []AgentRun {
	out := make([]AgentRun, 0, len(a.order))
	for _, id := range a.order {
		out = append(out, a.runs[id].AgentRun)
	}
	return out
}

// changed tells the windows how the runs are, a moment from now, so that
// a reply streaming in doesn't send an event per word.
func (a *Agents) changed() {
	if a.queued {
		return
	}
	a.queued = true
	time.AfterFunc(120*time.Millisecond, func() {
		a.mu.Lock()
		a.queued = false
		list := a.runList()
		a.mu.Unlock()
		AgentRunsChanged.Broadcast(list)
	})
}

// Stop stops an agent writing a reply, or forgets one that failed.
func (a *Agents) Stop(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r := a.runs[id]; r != nil {
		if r.cancel != nil {
			r.cancel()
		}
		a.forget(id)
	}
}

// stopAll runs under the store write lock. A run registered before the
// switch can no longer read a thread, commit a reply or retry in the new library.
func (a *Agents) stopAll() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.runs) == 0 {
		return
	}
	for _, r := range a.runs {
		if r.cancel != nil {
			r.cancel()
		}
	}
	clear(a.runs)
	a.order = nil
	a.changed()
}

// Retry runs again an agent that couldn't reply.
func (a *Agents) Retry(id string) error {
	defer a.s.read()()
	a.mu.Lock()
	r := a.runs[id]
	if r == nil || r.State != "failed" {
		a.mu.Unlock()
		return nil
	}
	a.forget(id)
	a.mu.Unlock()
	return a.ask(r.Post, r.Agent)
}

// forget drops a run; a.mu is held.
func (a *Agents) forget(id string) {
	delete(a.runs, id)
	a.order = slices.DeleteFunc(a.order, func(x string) bool { return x == id })
	a.changed()
}

// Ask has an agent reply to a post.
func (a *Agents) Ask(postID, name string) error {
	defer a.s.read()()
	return a.ask(postID, name)
}

func (a *Agents) ask(postID, name string) error {
	agent, ok := a.agent(name)
	if !ok {
		return fmt.Errorf("there's no agent named @%s", name)
	}
	post, err := a.s.livePost(postID)
	if err != nil {
		return err
	}
	a.start(post, agent)
	return nil
}

// onPost has the agents a new post mentions reply to it; with none, a reply
// to an agent's post goes on with that agent.
func (a *Agents) onPost(p Post) {
	if p.Author != "" {
		return
	}
	var asked []AgentConfig
	for _, name := range mentions(p.Title + "\n" + p.Body) {
		if agent, ok := a.agent(name); ok {
			asked = append(asked, agent)
		}
	}
	if len(asked) == 0 && p.Ref != nil && p.Ref.Author != "" {
		if agent, ok := a.agent(p.Ref.Author); ok {
			asked = append(asked, agent)
		}
	}
	for _, agent := range asked {
		a.start(p, agent)
	}
}

// start registers the run under the store read lock. Always acquire the
// store lock before a.mu when both are needed.
func (a *Agents) start(post Post, agent AgentConfig) {
	id := post.ID + ":" + agent.Name
	ctx, cancel := context.WithTimeout(context.Background(), agentTimeout)
	a.mu.Lock()
	if old := a.runs[id]; old != nil {
		if old.State == "running" {
			a.mu.Unlock()
			cancel()
			return
		}
		a.forget(id)
	}
	r := &agentRun{AgentRun: AgentRun{ID: id, Post: post.ID, Agent: agent.Name, State: "running", StartedAt: nowMs()}, cancel: cancel}
	a.runs[id] = r
	a.order = append(a.order, id)
	a.changed()
	a.mu.Unlock()

	go func() {
		defer cancel()
		text, err := a.run(ctx, r, agent, post)
		if err == nil {
			err = a.reply(ctx, r, post, text)
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.runs[id] != r {
			return // stopped
		}
		if err != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				err = fmt.Errorf("took longer than %d minutes", int(agentTimeout.Minutes()))
			}
			log.Printf("agent @%s on %s: %v", agent.Name, post.ID, err)
			r.State, r.Error, r.Activity, r.cancel = "failed", err.Error(), "", nil
			a.changed()
			return
		}
		a.forget(id)
	}()
}

// reply posts what an agent wrote, under the post it answers and with its
// tags. A reply too long for a post comes whole as a text attachment.
func (a *Agents) reply(ctx context.Context, r *agentRun, to Post, text string) error {
	defer a.s.read()()
	tx, err := a.s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	text = strings.TrimSpace(text)
	in := NewPost{Body: text, Tags: to.Tags, ReplyTo: to.ID}
	if utf8.RuneCountInString(text) > maxBody {
		att, err := insertText(tx, "Full reply", text)
		if err != nil {
			return err
		}
		cut := []rune(text)[:maxBody-200]
		short := string(cut)
		if i := strings.LastIndex(short, "\n"); i > len(short)/2 {
			short = short[:i]
		}
		in.Body = short + "\n\n*The full reply is attached.*"
		in.Attachments = []string{att.ID}
	}
	if _, err := a.s.insertPost(tx, in, r.Agent); err != nil {
		return err
	}
	// Stop can cancel while we're waiting for SQLite. Serialize only the
	// final commit with Stop, and never publish for a replaced run.
	a.mu.Lock()
	if a.runs[r.ID] != r {
		a.mu.Unlock()
		return context.Canceled
	}
	err = tx.Commit()
	a.mu.Unlock()
	if err == nil {
		postsChanged()
	}
	return err
}

// ---- Running pi ----

// Pi says where pi is, finding it if need be.
func (a *Agents) Pi() PiStatus {
	setting := a.cfg.get().PiPath
	if setting != "" {
		setting = tilde(setting)
	}
	found := a.findPi()
	if found != "" {
		found = tilde(found)
	}
	path, _, err := a.piPath()
	if err != nil {
		return PiStatus{Error: err.Error(), Setting: setting, Found: found}
	}
	st := PiStatus{Path: tilde(path), Setting: setting, Found: found}
	if st.Version, err = a.version(path); err != nil {
		st.Error = err.Error()
	}
	return st
}

// SetPiPath sets where pi is, for when Tori can't find it; "" has Tori
// find it again. A path may start with ~ for the home folder.
func (a *Agents) SetPiPath(path string) (PiStatus, error) {
	path = strings.TrimSpace(path)
	if rest, ok := strings.CutPrefix(path, "~"); ok && (rest == "" || rest[0] == '/') {
		home, _ := os.UserHomeDir()
		path = home + rest
	}
	if path != "" {
		path = filepath.Clean(path)
		if !filepath.IsAbs(path) {
			return a.Pi(), errors.New("enter the full path to pi, such as ~/.local/bin/pi")
		}
		fi, err := os.Stat(path)
		switch {
		case err != nil:
			return a.Pi(), fmt.Errorf("there's nothing at %s", tilde(path))
		case fi.IsDir():
			p := filepath.Join(path, "pi")
			if fi, err := os.Stat(p); err != nil || fi.IsDir() {
				return a.Pi(), fmt.Errorf("%s is a folder without pi in it", tilde(path))
			}
			path = p
		case fi.Mode()&0o111 == 0:
			return a.Pi(), fmt.Errorf("%s isn't a program", tilde(path))
		}
	}
	if err := a.cfg.update(func(c *configData) { c.PiPath = path }); err != nil {
		return a.Pi(), err
	}
	return a.Pi(), nil
}

// piPath is pi's executable: the one chosen, or the first on the user's
// PATH or in the places pi's installers use.
func (a *Agents) piPath() (path string, chosen bool, err error) {
	if p := a.cfg.get().PiPath; p != "" {
		if fi, err := os.Stat(p); err != nil || fi.IsDir() {
			return "", true, fmt.Errorf("pi isn't at %s anymore", tilde(p))
		}
		return p, true, nil
	}
	if p := a.findPi(); p != "" {
		return p, false, nil
	}
	return "", false, errors.New("pi isn't installed, or Tori can't find it")
}

// findPi is the first pi on the user's PATH or in the places pi's
// installers use, or "".
func (a *Agents) findPi() string {
	for _, dir := range filepath.SplitList(envValue(a.environ(), "PATH")) {
		if dir == "" {
			continue
		}
		p := filepath.Join(dir, "pi")
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// version runs pi --version, once per executable.
func (a *Agents) version(path string) (string, error) {
	a.piMu.Lock()
	defer a.piMu.Unlock()
	if v, ok := a.piVersion[path]; ok {
		return v, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Env = a.environ()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("pi didn't start: %s", firstLine(string(out), err))
	}
	v := strings.TrimSpace(string(out))
	if i := strings.LastIndexByte(v, '\n'); i >= 0 {
		v = strings.TrimSpace(v[i+1:])
	}
	a.piVersion[path] = v
	return v, nil
}

// Models lists the models pi can use, asking pi once per executable unless
// refresh asks again.
func (a *Agents) Models(refresh bool) (PiModels, error) {
	path, _, err := a.piPath()
	if err != nil {
		return PiModels{Models: []PiModel{}}, err
	}
	a.piMu.Lock()
	cached, ok := a.piModels[path]
	a.piMu.Unlock()
	if ok && !refresh {
		return cached, nil
	}
	ms, err := a.askModels(path)
	if err != nil {
		return PiModels{Models: []PiModel{}}, err
	}
	a.piMu.Lock()
	a.piModels[path] = ms
	a.piMu.Unlock()
	return ms, nil
}

// piModel is a model as pi's RPC mode describes it.
type piModel struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Provider  string `json:"provider"`
	Reasoning bool   `json:"reasoning"`
	// ThinkingLevelMap maps a thinking level to the provider's: null for
	// one the model doesn't support.
	ThinkingLevelMap map[string]json.RawMessage `json:"thinkingLevelMap"`
}

// thinkingLevels are the levels a model supports, as pi's
// getSupportedThinkingLevels says: xhigh and max only if its map has them.
func (m piModel) thinkingLevels() []string {
	if !m.Reasoning {
		return []string{"off"}
	}
	var out []string
	for _, level := range thinkingLevel[1:] {
		v, ok := m.ThinkingLevelMap[level]
		if ok && string(v) == "null" || !ok && (level == "xhigh" || level == "max") {
			continue
		}
		out = append(out, level)
	}
	return out
}

// askModels asks pi, in its RPC mode, for the models it can use and for
// its default model and thinking level.
func (a *Agents) askModels(path string) (PiModels, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--mode", "rpc", "--no-session", "--no-tools", "--no-skills",
		"--no-context-files", "--no-prompt-templates", "--no-themes", "--offline")
	home, _ := os.UserHomeDir()
	cmd.Dir = home
	cmd.Env = a.environ()
	detach(cmd)
	// Closing its input, once it has the questions, ends it.
	cmd.Stdin = strings.NewReader(`{"id":"models","type":"get_available_models"}` + "\n" + `{"id":"state","type":"get_state"}` + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &limitedWriter{w: &stderr, n: 16 << 10}
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return PiModels{}, errors.New("pi took too long to list its models")
	}
	res := PiModels{Models: []PiModel{}}
	got := false
	for _, line := range bytes.Split(out, []byte("\n")) {
		var r struct {
			ID      string          `json:"id"`
			Type    string          `json:"type"`
			Success bool            `json:"success"`
			Error   string          `json:"error"`
			Data    json.RawMessage `json:"data"`
		}
		if json.Unmarshal(line, &r) != nil || r.Type != "response" {
			continue
		}
		if !r.Success {
			if r.ID == "models" {
				return res, fmt.Errorf("pi couldn't list its models: %s", r.Error)
			}
			continue
		}
		switch r.ID {
		case "models":
			var d struct {
				Models []piModel `json:"models"`
			}
			if err := json.Unmarshal(r.Data, &d); err != nil {
				return res, fmt.Errorf("reading pi's models: %w", err)
			}
			for _, m := range d.Models {
				name := m.Name
				if name == "" {
					name = m.ID
				}
				res.Models = append(res.Models, PiModel{ID: m.Provider + "/" + m.ID, Provider: m.Provider, Name: name, Thinking: m.thinkingLevels()})
			}
			got = true
		case "state":
			var d struct {
				Model         *piModel `json:"model"`
				ThinkingLevel string   `json:"thinkingLevel"`
			}
			if json.Unmarshal(r.Data, &d) == nil && d.Model != nil {
				res.Default = d.Model.Provider + "/" + d.Model.ID
				res.DefaultThinking = d.ThinkingLevel
			}
		}
	}
	if !got {
		if err == nil {
			err = errors.New("no answer")
		}
		return res, fmt.Errorf("pi couldn't list its models: %s", firstLine(lastLines(stderr.String(), 3), err))
	}
	return res, nil
}

// environ is the environment pi runs in: the user's login shell's, which
// has the PATH and API keys a Terminal would, since an app started from the
// Dock or Finder gets neither. The places pi's installers use come last.
func (a *Agents) environ() []string {
	a.envOnce.Do(func() {
		env := loginEnv()
		if env == nil {
			env = os.Environ()
		}
		home, _ := os.UserHomeDir()
		extra := []string{
			filepath.Join(home, ".local/bin"),
			filepath.Join(home, ".pi/agent/bin"),
			filepath.Join(home, ".bun/bin"),
			filepath.Join(home, ".npm-global/bin"),
			filepath.Join(home, ".volta/bin"),
			"/opt/homebrew/bin",
			"/usr/local/bin",
		}
		path := envValue(env, "PATH")
		for _, d := range extra {
			if !slices.Contains(filepath.SplitList(path), d) {
				path += string(filepath.ListSeparator) + d
			}
		}
		a.env = setEnv(env, "PATH", strings.TrimPrefix(path, string(filepath.ListSeparator)))
	})
	return a.env
}

// loginEnv reads the environment of the user's login shell, or nil.
func loginEnv() []string {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	const mark = "__TORI_ENV__"
	cmd := exec.CommandContext(ctx, shell, "-l", "-i", "-c", "printf '"+mark+"'; env -0")
	cmd.Stdin = nil
	cmd.Stderr = io.Discard
	detach(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	i := bytes.LastIndex(out, []byte(mark))
	if i < 0 {
		return nil
	}
	var env []string
	for _, kv := range bytes.Split(out[i+len(mark):], []byte{0}) {
		if k, _, ok := strings.Cut(string(kv), "="); ok && k != "" && !strings.ContainsAny(k, "\n ") {
			env = append(env, string(kv))
		}
	}
	if envValue(env, "PATH") == "" {
		return nil
	}
	return env
}

func envValue(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], key+"="); ok {
			return v
		}
	}
	return ""
}

func setEnv(env []string, key, value string) []string {
	out := slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.HasPrefix(kv, key+"=") })
	return append(out, key+"="+value)
}

func firstLine(s string, err error) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return err.Error()
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// piEvent is the part of a pi --mode json event Tori reads.
type piEvent struct {
	Type    string `json:"type"`
	Message *struct {
		Role    string `json:"role"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StopReason   string `json:"stopReason"`
		ErrorMessage string `json:"errorMessage"`
	} `json:"message"`
	AssistantMessageEvent *struct {
		Type  string `json:"type"`
		Delta string `json:"delta"`
	} `json:"assistantMessageEvent"`
	ToolName string `json:"toolName"`
}

// piArgs are the arguments that run pi as an agent, for a conversation.
func piArgs(agent AgentConfig, system, prompt string, images []string) []string {
	args := []string{"--mode", "json", "--print", "--no-session", "--no-context-files"}
	if agent.Model != "" {
		args = append(args, "--model", agent.Model)
	}
	if agent.Thinking != "" {
		args = append(args, "--thinking", agent.Thinking)
	}
	switch agent.Tools {
	case "":
		args = append(args, "--no-tools")
	case "*":
	default:
		args = append(args, "--tools", agent.Tools)
	}
	args = append(args, "--system-prompt", system)
	for _, img := range images {
		args = append(args, "@"+img)
	}
	return append(args, "--", prompt)
}

// run has pi write an agent's reply to a post, and returns it.
func (a *Agents) run(ctx context.Context, r *agentRun, agent AgentConfig, post Post) (string, error) {
	path, _, err := a.piPath()
	if err != nil {
		return "", err
	}
	chain, files, lib, err := a.s.agentContext(ctx, post.ID)
	if err != nil {
		return "", err
	}
	prompt, images := agentPrompt(chain, agent.Name, files)
	exe, _ := os.Executable()
	cmd := exec.CommandContext(ctx, path, piArgs(agent, agentSystem(agent, exe, time.Now()), prompt, images)...)
	home, _ := os.UserHomeDir()
	cmd.Dir = home
	// Its tools reach the open library through the tori command.
	cmd.Env = setEnv(a.environ(), "TORI_LIBRARY", lib)
	detach(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &limitedWriter{w: &stderr, n: 64 << 10}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("pi didn't start: %w", err)
	}
	final, failure := readPi(out, func(text, activity string) {
		a.mu.Lock()
		if a.runs[r.ID] == r {
			r.Text, r.Activity = text, activity
			a.changed()
		}
		a.mu.Unlock()
	})
	werr := cmd.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	switch {
	case failure != "":
		return "", errors.New(failure)
	case werr != nil:
		return "", fmt.Errorf("pi stopped: %s", firstLine(lastLines(stderr.String(), 3), werr))
	case final != "":
		return final, nil
	}
	return "", errors.New("pi gave no answer")
}

// readPi reads pi's events until it ends, telling progress what the agent
// has written so far and the tool it is using. It returns the text of its
// last message, or why it failed.
func readPi(out io.Reader, progress func(text, activity string)) (final, failure string) {
	br := bufio.NewReader(out)
	var text, activity string
	for {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var ev piEvent
			if json.Unmarshal(line, &ev) == nil {
				switch ev.Type {
				case "message_start":
					if ev.Message != nil && ev.Message.Role == "assistant" {
						text, final = "", ""
					}
				case "message_update":
					if e := ev.AssistantMessageEvent; e != nil && e.Type == "text_delta" {
						text += e.Delta
						progress(text, activity)
					}
				case "message_end":
					if m := ev.Message; m != nil && m.Role == "assistant" {
						// Only the last completed answer can be published. A tool
						// call or a failed attempt can also contain prose.
						final, failure = "", ""
						if m.StopReason == "toolUse" {
							break // Wait for the answer after the tool result.
						}
						if m.StopReason != "stop" {
							failure = m.ErrorMessage
							if failure == "" {
								failure = "pi stopped: " + m.StopReason
							}
							break
						}
						var parts []string
						for _, c := range m.Content {
							if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
								parts = append(parts, c.Text)
							}
						}
						final = strings.Join(parts, "\n\n")
					}
				case "tool_execution_start":
					activity = ev.ToolName
					progress(text, activity)
				case "tool_execution_end":
					activity = ""
					progress(text, activity)
				}
			}
		}
		if err != nil {
			return strings.TrimSpace(final), failure
		}
	}
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " ")
}

type limitedWriter struct {
	w io.Writer
	n int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}

// agentSystem is the system prompt of an agent: what Tori is and how to
// reply, then its own instructions.
func agentSystem(agent AgentConfig, exe string, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are @%s, an AI agent inside Tori, a private timeline on one person's Mac where they write short posts, replies and articles for themselves, like a personal Twitter. They mentioned you in a post, or replied to one of yours, and what you write is posted in their timeline as your reply to it.\n\n", agent.Name)
	b.WriteString("Write only the reply: no greeting, no preamble and no sign-off, and don't restate the question. Make it as long as the post calls for; a short post usually wants a short reply. Write in the language they write in. Tori shows light Markdown: **bold**, *italic*, `code`, lists, > quotes, ``` code blocks, [links](https://…) and \"- [ ] \" checklists, but no headings or tables. A link to another post is tori://post/<id>.\n\n")
	fmt.Fprintf(&b, "It is %s.\n", now.Format("Monday, 2 January 2006, 15:04 MST"))
	if agent.Tools != "" && exe != "" {
		q := shellQuote(exe)
		fmt.Fprintf(&b, "\nYou can look through their posts with Tori's command line tool, which prints JSON: `%[1]s search \"words\"`, `%[1]s post list --limit 20`, `%[1]s post thread <id>`, `%[1]s tag list`; `%[1]s schema` describes every command. Read freely, but don't create, change or delete posts unless they ask you to.\n", q)
	}
	if agent.Prompt != "" {
		b.WriteString("\n" + agent.Prompt + "\n")
	}
	return b.String()
}

func shellQuote(s string) string {
	if plainArgRe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// agentPrompt is the conversation an agent answers, oldest post first, and
// the pictures of its last posts for pi to look at.
func agentPrompt(chain []Post, name, files string) (string, []string) {
	blocks := make([]string, len(chain))
	var images []string
	for i, p := range chain {
		recent := i >= len(chain)-2
		blocks[i] = promptPost(p, files, recent)
		if recent {
			for _, at := range p.Attachments {
				if at.Kind == KindImage && at.URL != "" && len(images) < 4 {
					images = append(images, filepath.Join(files, filepath.Base(at.URL)))
				}
			}
		}
	}
	// Too long: older posts are cut short, then left out, but the first.
	size := func() int {
		n := 0
		for _, b := range blocks {
			n += len(b)
		}
		return n
	}
	for i := 0; i < len(blocks)-1 && size() > maxPrompt; i++ {
		blocks[i] = truncate(blocks[i], 1500)
	}
	if len(blocks) > 2 && size() > maxPrompt {
		blocks[1] = "[Earlier posts of the thread are left out.]"
		for len(blocks) > 3 && size() > maxPrompt {
			blocks = slices.Delete(blocks, 2, 3)
		}
	}
	if len(blocks) > 0 && size() > maxPrompt {
		last := len(blocks) - 1
		blocks[last] = truncate(blocks[last], maxPrompt-size()+len(blocks[last]))
	}
	var b strings.Builder
	if len(chain) > 1 {
		b.WriteString("The conversation so far, oldest post first. Posts marked \"Me\" are the person's own; the others were written by agents.\n\n")
	} else {
		b.WriteString("The post:\n\n")
	}
	b.WriteString(strings.Join(blocks, "\n\n"))
	fmt.Fprintf(&b, "\n\nWrite your reply, as @%s, to the last post.", name)
	return b.String(), images
}

// promptPost is how a post reads to an agent.
func promptPost(p Post, files string, recent bool) string {
	var b strings.Builder
	who := "Me"
	if p.Author != "" {
		who = "@" + p.Author
	}
	fmt.Fprintf(&b, "--- %s · %s · tori://post/%s\n", who, time.UnixMilli(p.CreatedAt).Local().Format("2006-01-02 15:04"), p.ID)
	if p.Title != "" {
		fmt.Fprintf(&b, "Article: %s\n\n", p.Title)
	}
	if p.Body != "" {
		b.WriteString(p.Body + "\n")
	}
	for _, at := range p.Attachments {
		switch {
		case at.Kind == KindText:
			text := at.Text
			if !recent {
				text = truncate(text, 2000)
			}
			fmt.Fprintf(&b, "[Attached text, %q:\n%s\n]\n", at.Name, text)
		case at.URL != "":
			kind := "file"
			if at.Kind == KindImage {
				kind = "picture"
			}
			fmt.Fprintf(&b, "[Attached %s %q: %s]\n", kind, at.Name, filepath.Join(files, filepath.Base(at.URL)))
		}
	}
	for _, l := range p.Links {
		body := l.Body
		if l.Title != "" {
			body = l.Title + ": " + body
		}
		fmt.Fprintf(&b, "[Links to tori://post/%s: %s]\n", l.ID, truncate(strings.Join(strings.Fields(body), " "), 600))
	}
	return strings.TrimRight(b.String(), "\n")
}

// truncate cuts text to about n bytes, on a rune.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	n = max(n-1, 0)
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// ---- The store ----

// livePost loads a post that hasn't been deleted. The caller holds the store lock.
func (s *Store) livePost(id string) (Post, error) {
	posts, err := scanPosts(s.db.Query(`SELECT `+postCols+` FROM posts p WHERE p.id = ? AND p.deleted_at IS NULL AND p.purged_at IS NULL`, id))
	if err != nil {
		return Post{}, err
	}
	if len(posts) == 0 {
		return Post{}, errors.New("that post was deleted")
	}
	if err := s.fill(posts); err != nil {
		return Post{}, err
	}
	return posts[0], nil
}

// agentContext takes the thread and paths from the same library. A switch
// cancels existing runs under the write lock before swapping the database.
func (s *Store) agentContext(ctx context.Context, id string) ([]Post, string, string, error) {
	defer s.read()()
	if err := ctx.Err(); err != nil {
		return nil, "", "", err
	}
	chain, err := s.threadUpTo(id)
	return chain, s.files, s.dir, err
}

// threadUpTo is a post and the posts it replies to, up the thread, oldest
// first; deleted ones are left out.
func (s *Store) threadUpTo(id string) ([]Post, error) {
	var chain []Post
	seen := map[string]bool{}
	for id != "" && id != deletedRef && !seen[id] && len(seen) < maxThread {
		seen[id] = true
		var parent string
		var deleted bool
		err := s.db.QueryRow(`SELECT COALESCE(reply_to, ''), deleted_at IS NOT NULL FROM posts WHERE id = ? AND purged_at IS NULL`, id).Scan(&parent, &deleted)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return nil, err
		}
		if !deleted {
			posts, err := scanPosts(s.db.Query(`SELECT `+postCols+` FROM posts p WHERE p.id = ?`, id))
			if err != nil {
				return nil, err
			}
			chain = append(chain, posts...)
		}
		id = parent
	}
	if len(chain) == 0 {
		return nil, errors.New("that post was deleted")
	}
	slices.Reverse(chain)
	if err := s.fill(chain); err != nil {
		return nil, err
	}
	return chain, nil
}
