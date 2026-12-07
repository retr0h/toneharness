set allow-duplicate-variables

# Optional modules: mod? allows `just fetch` to work before .just/remote/ exists.
import? '.just/remote/go.just'
import? '.just/remote/md.just'
import? '.just/remote/just.just'

# No documentation site, so md formats every markdown file in the repository.
md_site_dir := ""

md_extra_excludes := ""

# Test files named for a concern that no production file owns, which
# CONTRIBUTING (File naming) allows. go-test-name-check skips each one.
#
# hints_test.go, ownrigs_test.go, pkg/mcp/coverage_public_test.go: walk the
#   whole command tree.
# compile/roundtrip_public_test.go: a plan through Lift and Lower and back.
# compile/shipped_public_test.go, tone/shipped_public_test.go,
#   audio/range_public_test.go: walk what the repository ships.
# catalogen/stale_public_test.go: the catalogs against the installed release.
# plan/coverage_public_test.go, rig/coverage_public_test.go: walk each field
#   of the contract.
# preset/fidelity_public_test.go: the round trip through Read and Write.
# sdk/device_public_test.go: a hardware round trip through one Session.
# device/empty_slot_public_test.go: a hardware test behind the device tag,
#   which Go keeps in a file of its own.
go_test_name_skip := "\
    hints_test.go \
    ownrigs_test.go \
    pkg/mcp/coverage_public_test.go \
    pkg/sdk/audio/range_public_test.go \
    pkg/sdk/device_public_test.go \
    pkg/sdk/internal/catalogen/stale_public_test.go \
    pkg/sdk/internal/compile/roundtrip_public_test.go \
    pkg/sdk/internal/compile/shipped_public_test.go \
    pkg/sdk/internal/device/empty_slot_public_test.go \
    pkg/sdk/plan/coverage_public_test.go \
    pkg/sdk/preset/fidelity_public_test.go \
    pkg/sdk/rig/coverage_public_test.go \
    pkg/sdk/tone/shipped_public_test.go"

# Not 100%: usb_darwin.go and reamp.go are the IOKit and audio-callback
# translation layers, unreachable without hardware. Counted rather than
# excluded, so the number gets worse if either grows.
go_coverage_target := "99"

# --- Fetch ---

# List the recipes
default:
    @just --list

# Fetch shared justfiles from osapi-justfiles
fetch:
    mkdir -p .just/remote
    curl -sSfL https://raw.githubusercontent.com/osapi-io/osapi-justfiles/refs/heads/main/go/go.just -o .just/remote/go.just
    curl -sSfL https://raw.githubusercontent.com/osapi-io/osapi-justfiles/refs/heads/main/md/md.just -o .just/remote/md.just
    curl -sSfL https://raw.githubusercontent.com/osapi-io/osapi-justfiles/refs/heads/main/just/just.just -o .just/remote/just.just

# --- Top-level orchestration ---

# Install all dependencies
deps:
    just go-deps
    just go-mod

# Run all tests
test:
    just license-check
    just go-test

# Round-trip a preset on an attached Helix. Overwrites TONEHARNESS_SCRATCH_SLOT and puts it back
test-device:
    go test -tags device -count=1 -v -run TestDevicePublicTestSuite ./pkg/sdk/

# --- Data generation ---
#
# The gear map is bootstrap data: it changes only when Line 6 ships new models,
# so the result is committed and this is run by hand after an HX Edit update.
# Python because the manual's model-name column uses a subset-embedded font no
# Go PDF library decodes. The frequently regenerated artifact is the catalog,
# and that is Go.

# Every .go file must carry the MIT licence header
license-check:
    #!/usr/bin/env bash
    set -euo pipefail
    missing=0
    while IFS= read -r f; do
      # Nobody writes generated code, so nobody puts a header on it. The
      # marker is what Go tooling itself keys on, so a generated file is
      # skipped whatever it is called and a hand-written one never is.
      # mockgen puts it on line 1, oapi-codegen under a package comment.
      generated=$(head -5 "$f")
      if grep -q '^// Code generated .* DO NOT EDIT\.$' <<<"$generated"; then
        continue
      fi
      # //go:build files carry the tag on line 1, blank line, then the header
      header=$(head -3 "$f")
      if ! grep -q "Copyright (c)" <<<"$header"; then
        echo "missing licence header: $f" >&2
        missing=$((missing+1))
      fi
    done < <(find . -name '*.go' -not -path './.git/*')
    if [ "$missing" -ne 0 ]; then
      echo "$missing file(s) missing the header — see CONTRIBUTING.md" >&2
      exit 1
    fi
    echo "licence header present on every .go file"

# Refresh the embedded catalog from a local HX Edit installation; skips without one
catalog:
    go generate ./pkg/sdk/internal/catalogen/

# Refresh the embedded corpus statistics from resources/schemas/corpus; skips without it
corpus:
    go generate ./pkg/sdk/internal/corpusgen/

# Rebuild resources/schemas/gear-map.json from a local HX Edit installation
gear-map:
    uvx --with pypdf --with fonttools python3 resources/schemas/extract_gear_map.py

# Separate one instrument out of every recording in a directory, for `toneharness measure --dir`
#
# A mix measures the band, so the instrument has to come out of it before any
# number describes the player. Python because Demucs is; the same category as
# ffmpeg converting an MP3, and nothing downstream of it leaves Go.
#
# INSTRUMENT is bass or guitar, and it chooses the model as well as the stem.
# The default four-source model has no guitar in it: drums, bass, vocals and
# one bucket called "other" holding everything else. Guitar needs htdemucs_6s,
# which separates six and is slower. A guitar stem is also a worse stem than a
# bass one — six sources share the same training and a guitar overlaps the
# vocals and the keys far more than a bass does — so a figure measured from it
# carries more of the rest of the band with it.
#
# `--with numpy` is not optional: Demucs does not declare it and fails without it.
#
# The audio is named rather than globbed. A player's directory also holds its
# corpus.yaml, and Demucs given that refuses the whole run rather than skipping
# it, so `IN/*` separated whichever tracks sort before "corpus" and stopped.
stems IN OUT INSTRUMENT="bass":
    #!/usr/bin/env bash
    set -euo pipefail
    model=htdemucs
    if [ "{{ INSTRUMENT }}" = "guitar" ]; then model=htdemucs_6s; fi
    shopt -s nullglob
    audio=({{ IN }}/*.mp3 {{ IN }}/*.wav {{ IN }}/*.flac {{ IN }}/*.m4a)
    if [ ${#audio[@]} -eq 0 ]; then echo "no audio in {{ IN }}" >&2; exit 1; fi
    uvx --from demucs --with numpy demucs -n "$model" \
      --two-stems={{ INSTRUMENT }} -o {{ OUT }} "${audio[@]}"
    echo "stems written to {{ OUT }}/$model — measure them with:"
    echo "    toneharness measure --dir {{ OUT }}/$model"

# Download one record into an artist's corpus, named for its manifest entry
#
# URL is the Spotify track the manifest links to, so the record measured is the
# one the evidence names. When spotdl cannot find the audio, pass
# "YOUTUBE|SPOTIFY" and it takes the audio from that video. The file is named
# TRACK because that is what `toneharness measure --manifest` matches against.
record DIR TRACK URL:
    uvx spotdl download "{{ URL }}" --output "{{ DIR }}/{{ TRACK }}.{output-ext}"
    @test -f "{{ DIR }}/{{ TRACK }}.mp3" || { echo "no {{ DIR }}/{{ TRACK }}.mp3: see docs/workflows/add-records-to-a-corpus.md" >&2; exit 1; }

# Read a TalkBass or Reddit thread as plain text, one post per author
#
# Both refuse an ordinary fetch and for different reasons: TalkBass checks the
# TLS handshake, Reddit checks the user agent. read_forum.py sends each what it
# wants, because sending both to both fails both.
forum URL:
    uvx --with curl_cffi python3 resources/read_forum.py "{{ URL }}"

# Search Reddit for threads worth reading
#
# SUB narrows it to one subreddit and may be left off. Reddit throttles hard,
# so an empty result means try again in a minute rather than that nothing is
# there. Finding the thread is the half a web search cannot do here: it has a
# session budget and reddit.com is blocked to it outright.
forum-search QUERY SUB="":
    uvx --with curl_cffi python3 resources/read_forum.py --search "{{ QUERY }}" {{ SUB }}

# Read a video's captions as plain text, for a rundown where the gear is spoken
#
# A rig rundown is an interview that happens to have been filmed, and often the
# only place an amplifier is named. Premier Guitar's 2015 ZZ Top article lists
# Dusty Hill's basses and never his amplifier; the video has his tech saying
# "he uses the JMP-1s and the Marshall Valvestate" out loud.
#
# The captions are automatic, so quote the model numbers as they arrive and say
# so: a Valvestate 8008 comes out "the 808s".
#
# just transcript https://www.youtube.com/watch?v=1x_kg6pOvGU
transcript URL:
    uvx --with yt-dlp python3 resources/read_transcript.py "{{ URL }}"

# Find videos worth reading the captions of
#
# Read the titles rather than skimming them. "Rig Rundown" is a tech walking a
# rack; "Bass Play Through" is somebody's hands and names no gear.
#
# just transcript-search "Rig Rundown Pantera Rex Brown bass"
transcript-search QUERY:
    uvx --with yt-dlp python3 resources/read_transcript.py --search "{{ QUERY }}"

# Search the open web for pages worth reading
#
# For finding a thread or an article, never for citing one: nothing here is
# evidence until somebody opens it. Brave answers a plain fetch where the other
# engines refuse, and rate-limits after a few queries, so pace it. Put the site
# in the query to reach TalkBass, which has no search anybody here can use:
#
# just web "site:talkbass.com geddy lee ampeg cabinets 1977"
web QUERY:
    uvx --with curl_cffi python3 resources/read_forum.py --web "{{ QUERY }}"

# Put the measured library into the form the sdk embeds
#
# The readings land in resources/sweeps/, where somebody looks at them. This is
# the step that gets them into the binary, through the same reader the binary
# uses, so a library that will not load is refused here.
pack-measured:
    go run ./pkg/sdk/measured/internal/pack \
        resources/sweeps/hx-stomp/fingerprints.json \
        pkg/sdk/measured/data/hx-stomp.json.gz

# Generate code
generate:
    just go-generate

# Format, lint, and generate before committing
ready:
    just generate
    just md-fmt
    just go-fmt
    just go-vet
    just just-fmt
