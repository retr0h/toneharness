# Contributing

Thanks for contributing to toneharness.

## Before you start

- Read the [Code of Conduct](CODE_OF_CONDUCT.md). It applies to every
  interaction in this repo.
- **Check existing work.** Is there an existing PR? Are there issues discussing
  the feature/change you want to make? Please make sure you consider/address
  these discussions in your work.
- **Backwards compatibility.** Will your change break existing consumers of
  toneharness? It is much more likely that your change will be merged if it is
  backwards compatible. Is there an approach you can take that maintains this
  compatibility? If not, consider opening an issue first so that API changes can
  be discussed before you invest your time into a PR.

## Prerequisites

Install tools using [mise]:

```bash
mise install
```

- **[Go] 1.27.** Pinned in `.mise.toml` and in `go.mod`, and continuous
  integration reads it from `go.mod` so the two cannot drift apart. They did
  once: a test asserted that a map keyed by `any` could not be encoded as JSON,
  which was true on Go 1.26 and stopped being true on 1.27, so it passed locally
  and failed in CI.
- **[uv].** Python package runner, and the only way Python enters this project.
  Nothing is installed into the repository: `uvx` fetches a tool, runs it and
  leaves. See [The language is Go](#the-language-is-go) for when that is
  allowed, which is rarely.
- **[ffmpeg].** Converts a recording to the WAV that `toneharness measure`
  reads. Only needed if you are measuring audio. `brew install ffmpeg`.
- **[just].** Task runner used for building, testing, formatting, and other
  development workflows. Install with `brew install just`.
- **[Node] 18 or newer.** Only for the optional Reddit MCP server described
  below. Nothing in the build uses it, and `just forum` does not need it.

### Reading the forums

TalkBass and Reddit are the two forums this project treats as first-class
sources, and **neither needs an account, a key or anything configured**.
`just forum` and `just forum-search` read both.

They block automated readers differently, which is why one script sends each a
different request. TalkBass fingerprints the TLS handshake, so curl_cffi
reproduces a browser's. Reddit refuses its JSON API to logged-out readers
whatever is sent, but still serves its RSS feeds to anything carrying a browser
user agent, and refuses the impersonated handshake TalkBass requires. Sending
both to both fails both.

Reddit throttles a logged-out reader to roughly a request a minute. The script
waits a 429 out and says so on stderr. **Treat an empty answer as the throttle
rather than as an absent source.** Those look identical, and confusing them is
the failure this project keeps having.

`.mcp.json` also declares a Reddit MCP server, which is convenience rather than
a dependency: it puts the same search in front of Claude as a tool. It needs no
credentials either, and it is pinned to a commit. Nothing in the repository
requires it, and a subagent or a script should use `just forum` instead.

### Claude Code

If you use [Claude Code] for development, install two plugins.

```
/plugin install commit-commands@claude-plugins-official

/plugin marketplace add pcvelz/superpowers
/plugin install superpowers-extended-cc@superpowers-extended-cc-marketplace
```

- **commit-commands.** Provides `/commit` and `/commit-push-pr` slash commands
  that follow the project's commit conventions.
- **[superpowers].** Required, not a suggestion. Every change to the shape of
  the system starts as a design record in `docs/superpowers/specs/`, and this is
  the plugin that writes them, turns them into plans and tracks the tasks those
  plans break into.

superpowers is built on Claude Code's task tools, and Claude Code 2.1.233 turned
those off by default. `.claude/settings.json` in this repository sets
`CLAUDE_CODE_ENABLE_TODO_TOOLS` to turn them back on. Without it the plugin
still loads, but every step that says to create a task does nothing. The list
belongs to the session. Work that outlives a session is a GitHub issue.

Settings are read at startup, so restart Claude Code after pulling a change to
that file.

Install the [unslop] skill as well. Every markdown change here goes through it,
so working without it means the next person runs it over your text.

## Setup

Fetch shared justfiles and install all dependencies:

```bash
just fetch
just deps
```

### Re-running the scaffold

`retemplate-go` brings this project up to a newer template. It reads
`.swamp-template.json`, which records what the last run wrote and the hash of
each file, and decides per file:

- A file **unchanged since generated** gets the current template's version.
- A file **edited here** is left alone, and named in the output.
- A file that is **absent** gets written.

Keep `.swamp-template.json` in the repository. Without it every file looks
edited, and a retemplate can only skip.

An orphan is a file an earlier template generated, this one no longer generates,
and nobody has edited. An `internal/cli/` left behind when the entry point moved
to `cmd/` is one. It gets reported, never deleted:

```
orphan internal/cli/cli.go: generated by an earlier template, no longer
       part of this one, and unchanged since. Safe to delete.
```

Check nothing imports it, then delete it. Left in place it compiles and passes
the gate while being unreachable, which is how it goes unnoticed.

Some files only make sense together: `main.go` imports `cmd`, `cmd` imports
`internal/<pkg>`; the library stub's test calls a function its source defines.
If one of them has been edited, the others are held rather than written, and the
output says so:

```
HOLD cmd/root.go: the entrypoint files this project already has came from an
     earlier template.
```

The run cannot merge your edit into the new shape. Either port the edit by hand,
or move those files aside and re-run to get the current set.

## Project structure

```text
main.go              a single call into cmd
cmd/                 cobra wiring: flags to a Client call to a renderer
pkg/cli/             how results look: theme, tables, detail, help
pkg/cli/internal/    the primitives every renderer shares. Invisible outside pkg/cli.
  paint/             the theme, the tables and the detail blocks
pkg/mcp/             the MCP server an agent runs: New, Run, RunOver, and Held for
                     whether it holds the pedal at that moment
pkg/mcp/internal/    one handler per tool. Invisible outside pkg/mcp.
  tools/             the handlers, and what registers them on a server
pkg/sdk/             the library. One directory, and the one that leaves.
pkg/sdk/client.go    the Client every wrapper rallies around
pkg/sdk/alias.go     the answer types, named here and declared in result
pkg/sdk/result/      what every operation answers with
pkg/sdk/tone/        the contract in data/, and both documents it describes:
                     a ToneSpec, which is an ask and the rig that answers it,
                     and a Setup, which is what somebody owns
pkg/sdk/tone/internal/
  gen/               Go types generated from the contract
pkg/sdk/translate/   a request and a setup become a rig
pkg/sdk/rig/         the rig half, and its validation. The types alias tone's
pkg/sdk/shipped/     a generated copy of marketplace/core, so the binary has it
  artists/           one file per player, and the evidence for each claim
  genres/            one file per genre the corpus can aim at
pkg/sdk/plan/        a resolved chain: what compile produces and editor reads
pkg/sdk/catalog/     what a device can do: blocks, parameters, DSP costs
pkg/sdk/corpus/      what real presets say about a device, measured
pkg/sdk/audio/       what a recording sounds like, as numbers. One
                     implementation, and everything measured goes through it.
pkg/sdk/measured/    what the device actually did, block by block
pkg/sdk/reamp/       push a signal through hardware and keep what comes back
pkg/sdk/cab/         build a cabinet the device does not have: capture one, or
                     match a target
pkg/sdk/preset/      read and write a .hlx preset file
pkg/sdk/slot/        addressing, 01A to 42C
pkg/sdk/solve/       slopes into a matrix, and the moves that close a gap
pkg/sdk/internal/    how the operations are done. Invisible outside pkg/sdk.
  atomicfile/        writing a file so a crash leaves the old one, not half
  packed/            gzipping a generated file, and rewriting it only when it
                     changed
  fileslots/         reading and editing the slots in a .hls, .hlb or .hlx
  deviceslots/       reading and editing the slots on an attached device
  backup/            what a device slot held, kept before a write replaces it
  presets/  rigs/    building and compiling a preset, and the rigs to build from
  attached/          listing what is on the bus
  catalogview/  musicview/  presetsview/   reading the catalog, the music and
                     the measured presets
  asking/            the questions a request too vague to build needs
  slug/              a human name becomes the identifier a contract demands
  catalogen/  corpusgen/       generating the catalog and the measurements
  compile/           a rig becomes a preset, and a preset becomes a rig
  editor/            what a device says becomes a chain, and back again
  setlist/           read and write .hls setlists and .hlb device backups
  device/            talk to a device over USB. One backend per OS; macOS has one.
  wire/              the framing a device speaks. Pure Go, no hardware needed.
resources/
  schemas/           the generated catalog, the gear map, the preset corpus
.claude/skills/      how to do each job. Five skills, each self-contained
marketplace/         rigs people use and send
  core/artists/      cited people, copied into pkg/sdk/shipped by a generator
  core/genres/       the sound of a genre, built by measurement rather than cited
  community/         submissions, loaded with --rigs. Same two directories
asset/               the logos the README shows
docs/                what is built and what is not, and the design records
  examples/          one of each document, commented. What the tests read
.github/workflows/   CI
```

## Where a package belongs

`pkg/` holds what something outside this repository would call. Everything else
lives in an `internal/` directory under the package that owns it.

Ask it of a package in this order, and if the answer is no three times the code
is application code however clean it is:

1. Would the cloud half of a service call it?
2. Would an agent on somebody's desktop call it?
3. Would a stranger writing their own tool call it?

The same test applies to each identifier inside a package under `pkg/`. Exported
means somebody outside the package calls it, and out there that means somebody
outside this repository plausibly would. Everything else is unexported, or it
belongs in its owner's `internal/`.

A private half sits under its owner, never at the top of the repository.
`pkg/sdk/internal/compile` can be imported from anything under `pkg/sdk` and
from nothing else, and `pkg/cli/internal/paint` the same for `pkg/cli`. Go
enforces that: an `internal/` directory is importable only from the tree rooted
at its parent. So the fence is exactly as wide as the owner, and when `pkg/sdk`
moves to a repository of its own, its private half goes with it and nothing is
left behind.

There is no top-level `internal/`. At the root it would be the widest fence
there is, readable by everything in the module and owned by no package, so no
extraction would take it along.

Tests of a private package still live beside it as `*_public_test.go`: the
suffix says how Go sees the surface, not who may import it.

### What to import if you are using this as a library

Start from `pkg/sdk`. Its `Client` does the work: build a preset from a rig,
read and write a device, read the catalog, measure a corpus. The other public
packages are the nouns it takes and hands back.

| to do this                                | import                                    |
| ----------------------------------------- | ----------------------------------------- |
| anything that does work                   | `sdk`                                     |
| write, read or validate a request         | `tone`                                    |
| turn a request and a setup into a rig     | `translate`                               |
| write, read or validate a rig             | `rig`                                     |
| use the rigs that ship                    | `shipped`                                 |
| ask what a device can do                  | `catalog`                                 |
| read what the corpus measured             | `corpus`                                  |
| measure what a recording sounds like      | `audio`                                   |
| read what a device measured               | `measured`                                |
| push a signal through hardware            | `reamp`                                   |
| build an impulse response                 | `cab`                                     |
| solve a chain's controls towards a target | `solve`                                   |
| read a resolved chain                     | `plan`                                    |
| read or write a `.hlx`                    | `preset`                                  |
| name a slot                               | `slot`                                    |
| read what an operation answered           | `result`, or the same types through `sdk` |
| render those answers the way the CLI does | `cli`                                     |
| serve the operations to an agent over MCP | `mcp`                                     |

`sdk.New()` with no options uses the built-in catalog and statistics, the rigs
that ship, and whatever device is on the USB bus. Anything that describes the
Client rather than one call is an option: `WithCatalog`, `WithStats`,
`WithRigs`, `WithUserRigs`, `WithBackupDir`, `WithCapture` and `WithTrace`.
`WithUserRigs` layers a directory over the rigs that ship, and the program
resolves where that directory is, as `cmd` does from `XDG_DATA_HOME`. Every
method takes a `context.Context` first. The library reads no environment
variable except `XDG_STATE_HOME`, so a program that wants `TONEHARNESS_USB_DUMP`
or `TONEHARNESS_USB_DEBUG` reads them itself and passes a writer in, as `cmd`
does.

The Client's device methods each claim the pedal, handshake and let it go. For
several operations in a row, `Client.Open` returns a `Session` that holds one
claim until `Close`. A Client has one Session open at a time.

A `.hls` setlist or `.hlb` backup on disk is addressed through
`Client.Setlist(path)`, which lists, reads, exports, imports, copies and swaps
with no hardware. Its edits take an `out` path, because they always write a new
file; a Session's edits take none, because they write the device and keep a
backup. A standalone `.hlx` is read with `Client.PresetFile`. A slot is a
`slot.Address` everywhere, and an export's format is a `Format`. The only input
structs are `Filter`, `Compile`, `NewRig` and `ExtendRig`, and every field of
each is read.

How each operation is done lives in `pkg/sdk/internal/`, where nothing outside
the library can reach it. That is what keeps this list short, and what lets the
implementation change without breaking a caller.

### Where the SDK ends

`pkg/sdk/internal/device`, `pkg/sdk/internal/wire` and `pkg/sdk/slot` are one
unit. Everything the device half needs from this module is those three, which
`go list -deps ./pkg/sdk/internal/device` says. If somebody ever asks for the
device half on its own, those three move and nothing else does.

`wire` is private. It is the framing a device speaks, which is how reading and
writing one is done rather than something a caller of the SDK names.

`slot` is in the unit because a device is addressed in slots. `01A` through
`42C` is how the pedal labels them and how the protocol counts them, and a
device library that could not say which slot it meant would be missing the noun.

The compiler keeps each `internal/` private to its owner. The owners are also
not to lean on each other: nothing under `pkg/sdk` reaches anything in the
module outside it, the CLI reaches only `cmd`, `pkg/cli`, `pkg/mcp` and
`pkg/sdk`, and the MCP server only `pkg/mcp` and `pkg/sdk`. Inside the library,
`pkg/sdk/internal/backup` reaches neither `device` nor `wire`, so the policy for
what a write keeps cannot come to depend on the transport.

## How the system works

**The domain lives in [.claude/skills/](.claude/skills/), not here.** Five
skills, each authoritative for its own part and each installable on its own, so
no fact is stated in two of them:

| Skill              | Owns                                                                      |
| ------------------ | ------------------------------------------------------------------------- |
| `build-a-rig`      | research, citing gear, resolving an ask, tuning after hearing it          |
| `write-a-spec`     | every field on the two contracts, and which document a fact belongs in    |
| `measure-a-device` | the reference signal, sweeps, what a control does, trusting a catalog     |
| `measure-music`    | growing a corpus, measuring records, players and genres, deriving words   |
| `work-a-device`    | reading and writing what a pedal holds, and the rules that keep one alive |

Each is a slim `SKILL.md` that routes, with the detail in `references/` read
only when the question calls for it. Read the skill that matches the task rather
than all five.

Four things sit outside them on purpose:

- `toneharness <command> --help`, or `go run main.go --help` from a checkout,
  lists every command and flag. **Nothing writes that down**, because the binary
  is the only thing that cannot be out of date
- [docs/architecture.md](docs/architecture.md) is the status board: what is
  built, what is not, and why the evaluator is a person
- Go doc on [`pkg/sdk/preset`](pkg/sdk/preset/) covers how a `.hlx` file is laid
  out
- [`pkg/sdk/internal/wire/README.md`](pkg/sdk/internal/wire/README.md) documents
  the USB protocol a device speaks, beside the code that speaks it

Keep that split. A fact about the domain belongs in the skill that owns it; a
fact about working on the project belongs here.

### A change to behaviour is a change to a skill

When a pull request changes something a skill describes, it updates that skill
in the same pull request. One skill owns each fact, so there is exactly one file
to change, and a skill that has drifted is worse than no skill: it is confident
and wrong.

The same rule that keeps a list out of a skill decides where a fact goes. If the
tool can print it, the skill says which command to run. If a person had to work
it out, the skill says it, once, in the skill that owns it.

## Code style

Go code is formatted by [gofumpt] and linted using [golangci-lint], enforced by
CI.

```bash
just go-fmt-check   # Check formatting
just go-fmt         # Auto-fix formatting
just go-vet         # Run linter
```

The linters that run are declared in `.golangci.yml`. Read them there rather
than looking for a list here. A copied list goes stale the first time the
configuration changes. Generated files (`*.gen.go`, `*.pb.go`) are excluded from
formatting.

### Documentation

Markdown files are formatted with [mdformat] through `uvx`. CI enforces it.

```bash
just md-fmt-check   # Check formatting
just md-fmt         # Auto-fix formatting
```

### Prose

mdformat handles layout. It has no opinion about the words, and the words are
where writing gives itself away as machine-generated.

Every markdown change here goes through the [unslop] skill before it is
committed, new files and edits alike. Run it while writing rather than as a
final polish, so nobody has to unpick the patterns later.

An agent invokes it as a skill rather than reading its file. In Claude Code that
is the `Skill` tool with `unslop`. Reading `SKILL.md` and applying the rules by
hand is the fallback for a session where that call fails, and a change made that
way has to say so, because the diff looks the same either way.

The tells are invisible from the inside, which is why this is a rule and not a
preference. The largest one here was the em dash. There were 242, and each stood
in for a decision the sentence had not made about whether the clause was a new
sentence, a parenthetical, or a list. One slopped paragraph is unremarkable. A
repository of them reads as though nobody was home.

Nothing checks this, and the rule came back once because of it. Em dashes went
from 242 to 0, and then to 45 across eighteen files including this one, over the
months nobody was counting.

Two places are exempt. Dated records under `docs/superpowers/` are superseded
rather than rewritten, so the words in one are what was written on the day. And
`CODE_OF_CONDUCT.md` and `LICENSE.md` are somebody else's words kept verbatim.

## Sourcing a rig

A rig's claims about real gear are the only knowledge in this repository that is
ours. Everything else is generated. So the standard for a claim is the same as
the standard for code, and the work of meeting it is research rather than
typing.

### Finish the research before opening the pull request

A change to a rig is finished when every claim it touches has a source somebody
opened, and not before.

**Correct what you find rather than reporting it.** Noticing that a citation is
wrong, or that it contradicts another line in the same file, is the start of the
job. A task is for work somebody else has to do, a decision that changes what
the preset builds, or a source behind a paywall. It is not somewhere to put a
problem so that it stops being yours.

**A url nobody opened is worse than no url**, because it looks like work. A
search result is a title and a guess at what the page says. Nine citations here
were entered that way and every one had to come out again. Open the page, quote
the sentence you are relying on, and if you cannot open it do not cite it.

**Follow a citation to the bottom.** The default rig's amplifier was sourced to
an aggregator, which was quoting Wikipedia, which cited a print magazine from
2006\. Three hops, and only the last one is a source.

**Two sources disagreeing usually means they answer different questions.** Check
whether one describes the studio and the other the stage, or whether one is
dated to the record and the other to a tour five years later, before deciding
either is wrong.

**A rig is not a notebook.** It carries claims and their sources. What was
searched for and not found belongs in a task. An absent field already says
nobody established it, so it needs no paragraph explaining the absence.

Which sources are worth searching, what each is good for, and which look like
sources and are not, is
[sources.md](.claude/skills/build-a-rig/references/sources.md). Search that list
rather than the open web. What the fields themselves mean is the contracts'
`description:` fields, and where each one goes is
[pair.md](.claude/skills/write-a-spec/references/pair.md).

### Changing a source is never one file

A record and a rig are joined by measurement, so a change at either end has to
be carried through in the same pull request. Half of it done leaves figures
describing audio nobody has any more.

Changing which **records** back a player:

1. Fetch the new audio under the manifest's own track name.
2. Re-separate it with `just stems IN OUT bass`. An entry with no stem measures
   as nothing.
3. Re-measure the player: `go run main.go measure recordings --dir <stems>`.
4. **Re-measure the whole corpus**:
   `go run main.go measure players --corpus resources/music/bass`. This is the
   step that gets forgotten. A word is earned by sitting outside the middle half
   of the *other* players, so one player's records moving moves the line
   everybody else is judged against. Nine rigs can change because one record
   did.
5. Update every word on an ask whose `measured` and `against` figures moved, in
   every pair rather than only the one whose records changed. A word the figures
   no longer earn goes, unless something other than a measurement holds it up.
6. Re-run the era check:
   `go run main.go rigs records --corpus resources/music/bass`.

Changing a **gear or instrument** claim:

1. The `chain`, `played` or `technique` entry, with its new evidence.
2. Its `confidence`, which is a judgement about the new source rather than
   something to leave at whatever the old one earned.
3. Anything else in the file that leaned on the old source. A citation is often
   quoted twice, for the amplifier and for the instrument, and correcting one
   while leaving the other is how a file ends up arguing with itself.
4. `just generate` if the contract changed. The Go types are compiled from
   `pkg/sdk/tone/data/tonespec.openapi.yaml` and are never hand-edited.
5. `go run main.go presets make --id <rig>` to confirm it still builds and the
   gear still resolves.

## Code standards

### Function signatures

Functions with parameters use multi-line format, one parameter per line, with
the closing parenthesis and the return types on a line of their own:

```go
func FunctionName(
    param1 type1,
    param2 type2,
) (returnType, error) {
}
```

Functions taking no parameters stay on one line:

```go
func Name() string {
}
```

Adding a parameter then shows as one added line rather than a rewritten
signature.

The rule covers every function and method declaration, test files included. Two
kinds are exempt. A function literal is usually a one-line callback, and an
interface method lists a shape rather than code anybody diffs. Generated files
are exempt too, because nobody writes them.

No linter checks the rule, because `lll` and `golines` only measure length. It
is a review rule, so read a signature when you touch one.

### File naming

Name a file for what it holds. Avoid `helpers.go`, `utils.go`, and names of that
kind: they describe where code was put rather than what it is, and they
accumulate whatever has no other home.

`types.go` holds only type declarations: structs, interfaces, constants, and
aliases. A function belongs in a file named for what it does.

A method on a type declared there may stay beside it, and several do:
`DataMeta`'s JSON marshalling, `Catalog.Symbol`, `ParamStats.Spread`. The rule
is about where behaviour lives, and a type's own marshalling is part of the type
rather than behaviour of its own. A method that does real work, or that needs
anything the type does not carry, goes in a file named for what it does.

A test file is named for the production file it tests. Where tests grow too
large to read, split the production file first so each test file keeps a
counterpart, rather than splitting tests away from the file they cover.

Three kinds of test file are named for something else, and each is deliberate.
`export_test.go` is Go's own idiom for reaching a package's internals from an
external test, and is named that because the compiler says so. A test behind a
build tag, such as `device`, needs a file of its own, because Go applies the tag
to the whole file, and the production file's test file already holds the tests
that run without it. Name it for what it does on the hardware. And a few tests
cover a concern no single file owns: a round trip through a reader and a writer,
a walk over every rig that ships, a contract loaded and checked against the
types generated from it. Those are named for the concern.

Each kind is a decision somebody made rather than a file that drifted, so name a
test file for what it covers and say why when it is not `export_test.go`.

### Errors live with whoever produces them

There is no shared errors package. `catalog` owns `ErrBadParam` because
`ParamValue` produces it; `rig` owns `ErrUnknownBlock`, `ErrOverBudget` and
`ErrBadTopology`. `rig` imports `catalog`, so the one error both need lives in
`catalog` and no cycle is possible.

Each error is a sentinel plus a struct carrying the detail, so callers match
with `errors.Is` and reach the detail with `errors.As`.

**Omit the receiver name when unused**, as in
`func (*OverBudgetError) Unwrap()`. `revive`'s `unused-receiver` says rename it
to `_`; `receiver-naming` says never use `_`. Omitting is the only form
satisfying both.

### The language is Go

Go, unless Go cannot do it. Not a preference: a second language is a second home
for decisions, and a decision with two homes drifts.

That is not hypothetical here. The measuring loop was written in Python because
it needed an audio interface, and it computed its own band shares and centre of
gravity in a few lines of numpy. Held against `pkg/sdk/audio` on the same file,
it read the reference bass as 98.6% low at 95Hz where the real measurement says
93% and 138Hz. Three things differed, none of them visible in a number, and the
result was that every block measured was incomparable with every record measured
while both looked entirely reasonable. It also wrote its recordings through a
library that defaults to 16-bit, so every reading was quantised before it was
measured.

Both were found by holding the two implementations against each other. Neither
would have been found by reading either one.

So Python is allowed only where there is nothing in Go to call, and the test is
that question rather than how much quicker the script would be:

- `just md-fmt` formats markdown with [mdformat].
- `just gear-map` reads the Pilot's Guide PDF, whose model-name column uses a
  subset-embedded font no Go library decodes.
- `just stems` separates a bass part out of a finished record with [Demucs], a
  trained model with no equivalent in Go. See the
  [measure-music](.claude/skills/measure-music/README.md) skill.
- `just forum` and `just web` reach sites that refuse an ordinary fetch, one
  checking the TLS handshake and the other the user agent.

Audio playback and capture is not on that list, and used to be. `pkg/sdk/reamp`
opens a duplex stream through miniaudio, so pushing a signal through a pedal and
measuring what comes back is one language from end to end.

### Generated code

No Python, no shell one-offs in the build. Anything regenerating an artifact is
a Go program carrying a `//go:generate` directive, run by `go generate ./...`,
which `just generate` invokes and `just ready` includes. A generator lives
beside what it generates. Generated files are `*.gen.go` or live under `gen/`.

One exception, and it is outside the build:
`resources/schemas/extract_gear_map.py` reads the model-to-gear table out of HX
Edit's manual. The manual's model-name column uses a subset-embedded font no Go
PDF library decodes, and it runs once per Line 6 release rather than on every
build. `just gear-map` invokes it; nothing in `just test` or `just ready` does.

It sits beside `resources/schemas/gear-map.json` for the same reason every other
generator sits beside its output. It writes there by a path relative to itself,
so which directory you run it from does not matter.

### The contract carries its own version

`info.version` at the top of `pkg/sdk/tone/data/tonespec.openapi.yaml` is the
version of the contract, and it moves whenever that file does. A test pins the
contract's sha256 against it, so a change that leaves the version alone fails
with the hash it got.

Nothing regenerates the pair. `just generate` compiles the Go types out of the
contract and never touches the version, which is how it sat at 2.0.0 through
four merged pull requests that changed the file.

Every document states the version it was written against, in a `version` beside
`schema`, and one without it is refused. The reader checks the major, because a
different major means something that used to validate no longer does; a later
minor or patch is accepted. Anything the SDK writes is stamped with this
binary's version, and a document read and written back keeps the version it
arrived with.

Which number moves: major for a document that used to validate and no longer
does, minor for anything added, patch for wording that changes nothing about
what is accepted. A `description:` is the grammar for its field rather than a
comment on it, so a sentence rewritten to refuse something is major.
[write-a-spec's versions.md](.claude/skills/write-a-spec/references/versions.md)
has the detail and how the jump from 2.0.0 was worked out.

### Regenerating the catalog and corpus

Nobody using toneharness does this. The catalog and the corpus statistics are
committed and embedded in the binary.

`just generate`, which `just ready` runs, refreshes both through `go generate`.
Each needs inputs that are not in the repository, so each skips with a line
saying what is missing, and writes only when what it built differs from the
committed file:

| refreshes                                    | needs                                        | get it with                         |
| -------------------------------------------- | -------------------------------------------- | ----------------------------------- |
| `pkg/sdk/catalog/data/hx-stomp.json.gz`      | a licensed HX Edit install, and the gear map | `just gear-map`, once per release   |
| `pkg/sdk/corpus/data/hx-stomp.stats.json.gz` | the presets in `resources/schemas/corpus/`   | `resources/schemas/corpus/fetch.sh` |

The catalog runs first, so the corpus is measured against the catalog as it now
is. `just catalog` and `just corpus` run one of them on its own. Commit whatever
changed.

On a machine with HX Edit installed, `just test` also fails once the installed
release is not the one the catalog came from
(`TestTheCatalogMatchesTheInstalledRelease`), which means `just generate` has
something to do. Without HX Edit it skips.

### Nothing here is one pedal on one laptop

Every number that describes hardware is somebody else's different number, and
each of these has already been a bug:

| Varies with     | Do not hardcode                                                                                                                                           |
| --------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| the Helix model | how many audio channels it presents. Ask the device; a Stomp is 8 in and 8 out                                                                            |
| the Helix model | the routing enum indices. The same file carries separate lists for a Stomp, an LT and the plugin                                                          |
| the Helix model | how many blocks, paths and snapshots it holds. `plan.LimitsFor` answers, keyed by the catalog's device name                                               |
| the computer    | the audio device's name and its backend. `--hardware` names one, or two comma separated to play and record on different devices                           |
| the computer    | the sample rate. 48kHz is what every committed figure was taken at, and the loop checks it rather than assuming it                                        |
| the computer    | **its output volume, when it is the thing playing the reference.** Every figure moves with it, so `--volume` pins it and the file records what it reached |
| the room        | whether a cable loops the output back to the input, or the return comes over USB, or the computer plays in and the pedal's output goes nowhere            |

A figure measured on one device is a figure about that device. Say which. The
measuring rig is a variable too, and the one that has mattered most.
[measure-a-device's signal-path](.claude/skills/measure-a-device/references/signal-path.md)
says why.

### Go patterns

- Error wrapping: `fmt.Errorf("context: %w", err)`, so the chain names each
  layer it passed through and stays inspectable with `errors.Is` and
  `errors.As`.
- Early returns rather than nesting the successful path inside conditionals.
- Unused parameters: rename to `_`.
- Import order: standard library, third party, then local, separated by blank
  lines.

### Where an interface lives

An interface belongs in the package that uses it, not the one that satisfies it.
That is Go's rule rather than this project's, and it has a reason: the consumer
knows which methods it needs, so the interface it declares is as small as its
use, and two consumers of the same thing get two different interfaces rather
than one that serves neither.

So a package that does work returns a struct. `pkg/compile` carries a
`Compiler`, `pkg/editor` a `Translator`, and both are empty types whose methods
are the package-level functions of the same name. The type exists only so a
caller can name what it depends on, the way `net/http` gives you a `Client`
alongside `Get`.

A caller then declares what it needs. `internal/fileslots` and
`internal/deviceslots` each want `Lift`; `internal/presets` wants `Resolve`,
`Fit` and `Lower`. Three interfaces over one struct that has all four methods,
each as small as its use.

In `internal/presets` the collaborators live in a `Deps` struct embedded in the
options. In `internal/fileslots` and `internal/deviceslots` they are fields of
`Flows`, the struct the Client builds once and whose methods are the operations,
so a call passes only addresses and paths. Either way every field is optional: a
zero value reaches the real thing. A caller names only what it wants to stand
something else in for, which is what `net/http` does with a nil `Transport`.

`internal/backup` decides what a device slot held is kept as. It declares a
`Decoder` interface and reads the device's answer through it, so it imports
neither `device` nor `wire`. `internal/deviceslots` hands one in, and asks its
`Backups` before any write.

`pkg/sdk` looks like the exception and is not one. `sdk.Open` returns the
`Editor` interface because the concrete type behind it is unexported and
`USBLister` has two build-tag variants, so there is no struct it could return.
Return an interface only when you cannot return the struct.

### Test doubles

A double for an interface this organization defines is generated with `mockgen`
and committed. Do not write a struct by hand to satisfy one.

Generated mocks live in a `mocks` package beside the code they mock, produced by
a `generate.go` holding the directive:

```go
package mocks

//go:generate go tool go.uber.org/mock/mockgen -source=../types.go -destination=types.gen.go -package=mocks
```

The generator is resolved through the module's tool dependencies, so every
checkout runs the version `go.mod` records. Destination files end in `.gen.go`
and are committed. Do not use `gen/` for mocks. That name is taken by API code
generation.

When the interface is **unexported**, a sibling package cannot work: the mock
has to import the package to name the types in the interface, and the package's
own tests have to import the mock. Generate it into the package instead, with a
destination scoped to tests so the mocking library stays out of the dependency
graph of anything that imports the package:

```go
// generate.go, in the package that declares the interface
package thispackage

//go:generate go tool go.uber.org/mock/mockgen -source=thing.go -destination=thing.gen_test.go -package=thispackage
```

Either way the directives live in a `generate.go` that holds no code, and the
generated file carries `.gen` so a reader knows not to edit it.

A test stands in for hardware through the Client it builds, never by swapping a
package variable. `pkg/sdk/export_test.go` holds a `WithDevices` setter that
takes a generated `device.Opener` mock, so each suite gets its own bus and can
call `t.Parallel()`.

Where call sites would otherwise repeat the same expectations, write a
constructor returning a configured mock rather than introducing a hand-written
type. The generated mock is still what satisfies the interface.

Three doubles are written by hand, because generating them buys nothing:

- One standing in for a standard library interface: `net.Conn`, `fs.File`,
  `io.Writer`, `slog.Handler`. Those do not move when our code does.
- One carrying a real implementation of the behavior under test, such as signing
  with a genuinely generated key pair.
- A recorder for a dependency called from a goroutine the test cannot join,
  where a generated mock would assert a call count at a moment the test cannot
  establish. State that reason where the recorder is defined.

### File headers

Every `.go` file somebody wrote MUST start with the MIT license header. See any
existing Go file in the repo for the exact format. Build-tagged files put
`//go:build` on line 1, blank line, then the header.

Generated files carry no header. A `*.gen.go` or `*.gen_test.go` is written by
`go generate` from a source that has one, nobody edits it, and the formatter
already leaves it alone. Adding a header to a file a generator overwrites means
teaching every generator to emit it, for a licence claim on output nobody
authored.

## Testing

### While you are working

Run the tests for what you are editing, with coverage, and nothing else:

```bash
just go_packages=./pkg/sdk/internal/editor/ go-unit-cov
```

It prints every function and its coverage. The repository is gated at 99%, so a
gap seen here is one nobody has to come back for: filling it while the code is
fresh costs a test, and finding it at the gate costs re-reading why the code is
shaped that way.

`go-unit-cov-gaps` is the same run with only the files short of full coverage,
opened as a heatmap. Both come from the shared justfiles rather than from
anything here, which is why `go_packages` is the way to scope them.

`just ready` and the full suite are for when a branch is going somewhere, not
for between edits. The gate installs tools, regenerates, formats, vets and runs
everything with the race detector, which is minutes rather than seconds, and on
a branch nobody is about to merge it buys nothing per change. Lint failures keep
until then.

Run the gate once, before opening a merge request, which is where it earns its
time.

```bash
just test           # Run all tests (lint + unit + coverage)
just go-unit       # Run unit tests only
just go-unit-cov   # Generate coverage report
go test -run TestName -v ./...  # Run a single test
```

Coverage is gated at 99%. `just test` fails if total coverage drops below it, so
a change that adds untested code fails locally and in CI:

```bash
just go-unit-cov-check   # Report coverage and fail below the target
```

The target is declared in `.github/codecov.yml` and in this repository's
`justfile`. Change both together.

It is 99 rather than 100 because of one file.
`pkg/sdk/internal/device/usb_darwin.go` is every call this project makes into
IOKit, translation and nothing more, and there is no way to reach it without a
device on the bus. Everything it forwards to is behind an interface and covered:
finding a device, choosing between two, claiming an interface, waiting on a busy
one, framing, sequence numbers, acknowledgements, opening a channel and making a
call all run against a bus a test supplies.

That file is counted rather than excluded on purpose. An exclusion hides how big
a file is; a target says what cannot be reached and gets worse if that file
grows. `.coverignore` holds only generated code and command wiring, and anything
added to it needs a better reason than being hard to test.

### With a device attached

One test needs a real Helix, and it writes to it. It reads a preset, writes it
into a slot you choose, reads that back and checks it carries the same chain,
then puts the slot back from the copy the write kept. It checks the chain rather
than the whole rig because import places blocks into a blank slot, so
footswitches, snapshot state and routing come from the blank.

**It cannot tell you the device can render what was written, and that gap has
already cost a night.** Reading a preset back walks the MessagePack and finds a
key wherever it sits; the device seeks to where it put one. So a document with
the right keys in the wrong order round-trips perfectly and draws an empty chain
on the pedal. This test passed throughout. What caught it was measuring the
audio.

So a preset that has to work on hardware is held to a preset hardware wrote, and
in two ways, because one of them was not enough.
`pkg/sdk/internal/deviceslots/testdata/hx-stomp.written.bin` is a device's own
answer for a slot and `hx-stomp.written.hlx` is what exporting it produces, and
building the second has to reproduce the first's chain, block for block and
value for value. That is the comparison that read through the decoder and missed
the key order.

`TestAChainIsWrittenTheWayTheDeviceWroteIt` in `pkg/sdk/internal/wire` is the
other: it writes a capture's own chain back into the document it came out of and
requires the chain section to be the same bytes. Any test that reads the result
back can miss a reordering; only a byte comparison cannot. Both run without a
device.

```bash
TONEHARNESS_SCRATCH_SLOT=42C just test-device                    # 01A into 42C
TONEHARNESS_SOURCE_SLOT=12B TONEHARNESS_SCRATCH_SLOT=42C just test-device
```

Quit HX Edit first. It sits behind the `device` build tag, so `just test` and
continuous integration never compile it. With no Helix attached it skips; with
no scratch slot named it fails and says so, because a slot on somebody's pedal
is theirs to choose. If the slot was empty it stays holding the copy.

### Validation layers are tested independently

`ValidateStructure`, `ValidateParams`, `ValidateTopology` and `ValidateBudget`
are separate functions with separate error types and separate suites. A combined
test says something failed without saying which layer, and which layer is the
only useful part. `Validate` composes them in the order giving the most
actionable first failure.

### A preset must survive being read and written

Reading a `.hlx` and writing it back reproduces the file exactly, and there is a
test over the whole corpus asserting it. A change that breaks that is a change
that silently rewrites somebody's preset.

An earlier version of this section claimed the opposite, that floats could not
survive a round trip, because 30% of corpus values are not exactly
float32-representable. That is true of float32 and irrelevant here: values are
parsed to float64, where `0.707` survives exactly.

Making it hold needed three things, and each is a rule for any field added
later:

- **Do not use `omitempty` on a field that can legitimately be empty.** It drops
  an explicit `""`, which is a different document from one with the field
  absent. Use a pointer, or keep the field raw.
- **Keep what is not modelled.** Presets carry fields nobody documented: song,
  band, author, an appVersion spelled two ways. `DataMeta` holds the name and
  preserves the rest verbatim.
- **Keep the form a value arrived in.** `device_version` appears as a number, as
  `"0"` and as `"0.00"`. Parsing and reprinting turns the last into the second,
  which is a change nobody asked for.

### Test file conventions

- Public tests: `*_public_test.go` in the package's `_test` package, exercising
  the exported surface. This is the default. The suffix and the package clause
  have to agree: nine files once said `_test.go` while sitting in a `_test`
  package, which reads as an internal test and is not one.
- Internal tests: `*_test.go` in the same package, for what the exported surface
  cannot reach.
- Suite naming: `*_public_test.go` → `{Name}PublicTestSuite`, `*_test.go` →
  `{Name}TestSuite`.
- `testify/suite` with table-driven cases.
- One suite method per function under test. Success, errors, and edge cases are
  rows in one table, not separate methods.
- `export_test.go` exposes unexported symbols to external tests, by alias or by
  setter. Do not use an alias to re-cover behavior the caller's own test already
  reaches; a helper with its own contract is what the pattern is for.

## Before committing

Run `just ready` before committing to ensure generated code, package docs,
formatting, and lint are all up to date:

```bash
just ready
```

## Branching

All changes should be developed on feature branches. Create a branch from `main`
using the naming convention `type/short-description`, where `type` matches the
[Conventional Commits] type:

- `feat/add-retry-logic`
- `fix/null-pointer-crash`
- `docs/update-api-reference`
- `refactor/simplify-handler`
- `chore/update-dependencies`

When using Claude Code's `/commit` command, a branch will be created
automatically if you are on `main`.

## Commit messages

Follow [Conventional Commits] with the 50/72 rule:

- **Subject line**: max 50 characters, imperative mood, capitalized, no period
- **Body**: wrap at 72 characters, separated from subject by a blank line
- **Format**: `type(scope): description`
- **Types**: `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `chore`
- Summarize the "what" and "why", not the "how"

Try to write meaningful commit messages and avoid having too many commits on a
PR. Most PRs should likely have a single commit (although for bigger PRs it may
be reasonable to split it in a few). Git squash and rebase is your friend!

## Submitting a pull request

- **Describe your changes.** Say what changed and why. A reviewer should not
  have to read the diff to learn the reason for it.
- **Issue/PR links.** Link any previous work such as related issues or PRs.
  Please describe how your changes differ to/extend this work.
- **Examples.** Add any examples or screenshots that you think are useful to
  demonstrate the effect of your changes.
- **Draft PRs.** If your changes are incomplete, but you would like to discuss
  them, open the PR as a draft and add a comment to start a discussion. Using
  comments rather than the PR description allows the description to be updated
  later while preserving any discussions.

## AI usage

This repo is written with AI assistance. All contributions are subject to the
[AI Usage Policy](AI_POLICY.md). Disclose the tool you used, and make sure you
can explain what your change does without the aid of AI tools.

## FAQ

> I want to contribute, where do I start?

All kinds of contributions are welcome, whether it's a typo fix or a shiny new
feature. You can also contribute by upvoting/commenting on issues or helping to
answer questions.

> I'm stuck, where can I get help?

If you have questions, open a [Discussion] on GitHub.

[claude code]: https://claude.ai/code
[conventional commits]: https://www.conventionalcommits.org
[demucs]: https://github.com/adefossez/demucs
[discussion]: https://github.com/retr0h/toneharness/discussions
[ffmpeg]: https://ffmpeg.org
[go]: https://go.dev
[gofumpt]: https://github.com/mvdan/gofumpt
[golangci-lint]: https://golangci-lint.run
[just]: https://just.systems
[mdformat]: https://pypi.org/project/mdformat/
[mise]: https://mise.jdx.dev
[node]: https://nodejs.org
[superpowers]: https://github.com/pcvelz/superpowers
[unslop]: https://github.com/cursor/plugins/blob/main/pstack/skills/unslop/SKILL.md
[uv]: https://docs.astral.sh/uv/
