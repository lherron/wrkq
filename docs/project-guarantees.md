# wrkq project guarantees

The ruled sentences and executable gates are in [architecture/guarantees.yaml](../architecture/guarantees.yaml).
The scratch gates run through `just verify`, including the post-push job, and
use a disposable owner and store. The separate schedule observes the live
store on mini.

## Scratch commands

```sh
just guarantee-gate
python3 -B tools/guarantees/scratch.py --seed 15721 --plant history
python3 -B tools/guarantees/scratch.py --seed 15721 --plant holder
python3 -B tools/guarantees/scratch.py --seed 15721 --plant replay
```

Each planted run exits 1 on its named predicate. The ordinary gate reports
per-seed operation counts, UUID/event matches with and without etags, no-op and
receipt comparisons, event-insert rollbacks, completion denials, and replay
coverage. It records actual elapsed time. The rollback checks refuse the event
insert inside the transaction. For a linked create they refuse the second
event, after the new task and its history have been staged. Copy attachment
finalization and other effects after commit are outside that assertion.

## Claim replay observation

One query-only SQLite transaction covers the entire comparison. Candidates are
the union of rows with claim evidence and UUIDs with claim or release events.
A single ordinary `task.created` event establishes generation zero because
the owner creation path initializes an unclaimed row. A copy or a snapshot
import without a creation event has no comparable anchor. A purge after the
anchor makes it unusable for a current row. A purged task without a row is
counted separately from other missing rows. Coverage counts are over
claim-relevant tasks, including across projects in the serving database.

Replay advances generation on acquisition, verifies the generation and prior
holder on release, and clears the holder while retaining the generation.
A legitimate acquisition with `takeOver=true` can follow either an existing
holder or a release. Losing the intervening release could leave the same
public projection. Etag gaps can come from unrelated writes. The observation
compares current state and detects contradictions in comparable histories.

The runner takes its checker revision from the checked-out commit and verifies
the checker files against it. It checks the owner's own revision, PID,
migration hash, and database identity on both sides of the snapshot. It emits
one JSON line. Local mismatch detail contains only a task ID, reason, and
relevant event ID, generation, or differing field names. Exit codes are 0 for
a nonempty pass, 1 for a mismatch, 2 for unavailable coverage, and 3 for failed
publication when requested.

The keyed project fact is `wrkq / guarantee.claim_replay`, written as
`agent:wrkq-claim-replay`, with key `guarantee.claim_replay:<run UUID>`. Every
attribute is a string on the wire.

| Attributes | Meaning |
| --- | --- |
| `outcome`, `reason` | `pass` / `compared`, `mismatch` / `claim-mismatch`, or `unavailable` with `timeout`, `unavailable`, or `zero-coverage` |
| `measured_at`, `elapsed_ms` | UTC measurement time and wall duration in milliseconds |
| `checker_revision`, `owner_revision` | Full Git revisions or `unknown` if they could not be measured |
| `candidates`, `compared`, `mismatches` | Candidate, comparable, and disagreeing task counts |
| `active`, `released`, `claim_events` | Comparable row holdership counts and number of claim/release events examined |
| `excluded_unanchored`, `excluded_purged`, `excluded_missing` | Counts of exclusions by cause |

## Primary acceptance on mini

1. In mini's canonical checkout at the delivered revision, use the ordinary
   `just install` lane and verify `~/.local/bin/wrkq server health`.
   This pilot and its move-etag prerequisite carry no migrations. The
   install recipe performs the schema-compatible owner restart.
2. Run the scratch gate with the installed binaries to verify the first two
   sentences end to end. On this revision, moves must have matching final
   row and history etags. After takeover, the old holder must be denied at
   the current etag, and the current holder must complete.
   ```sh
   python3 -B tools/guarantees/scratch.py --bin-dir "$HOME/.local/bin"
   ```
3. Measure the first real observation on mini before tuning the cadence or
   activating the job. These owner and database locations are from the mini
   daemon job. The run measures the actual revision pair and records its
   elapsed time, compared rows, exclusions, and mismatch count.
   ```sh
   python3 -B tools/guarantees/run_claim_replay.py \
     --db "$HOME/.praesidium-data/wrkq/wrkq.db" \
     --owner http://127.0.0.1:7171 \
     --token-file "$HOME/.config/wrkq/node-token"
   ```
4. Activate the committed launchd job explicitly on mini after the first
   measurement and run it once. The shared `just launchd-install` and
   `just launchd-uninstall` recipes operate on shared jobs.
   Its initial schedule is daily at 4:20 a.m. mini local time with a 30-second
   measurement budget. The freshness window defaults to 36 hours. Verify the
   job exit, its JSON line, and the new keyed fact. Confirm the fact's revisions
   match the checkout and serving owner selected for activation.
   ```sh
   replay_job=com.praesidium.wrkq-claim-replay
   replay_domain="gui/$(id -u)"
   plutil -lint "launchd/$replay_job.plist"
   mkdir -p "$HOME/Library/LaunchAgents" "$HOME/praesidium/var/logs/wrkq"
   install -m 644 "launchd/$replay_job.plist" "$HOME/Library/LaunchAgents/$replay_job.plist"
   launchctl bootstrap "$replay_domain" "$HOME/Library/LaunchAgents/$replay_job.plist"
   launchctl kickstart "$replay_domain/$replay_job"
   launchctl print "$replay_domain/$replay_job"
   tail -n 1 "$HOME/praesidium/var/logs/wrkq/claim-replay.log"
   "$HOME/.local/bin/wrkp" log wrkq --type guarantee.claim_replay --limit 1 --json
   ```
5. On the wrkq Foundry resident, reload project probes from the delivered
   checkout. File a dedicated `wrkq/fitkit/standup-project-probe` task and set
   `REPLAY_STANDUP_TASK` to its T-id. Attach `fitkit-standup@3` with the
   resident role. Configure `project-probe@3` with that task and the full
   serving owner revision selected at activation. Retain any other configured
   probe names and claim-replay overrides such as `max_age_seconds`.
   ```sh
   "$HOME/.local/bin/foundry" direct providers.reload '{}'
   "$HOME/.local/bin/foundry" direct fitkit.status '{"check":"project-probe"}'
   "$HOME/.local/bin/wrkf" task attach "$REPLAY_STANDUP_TASK" --workflow fitkit-standup@3 --role resident
   replay_params=$(jq -nc --arg task "$REPLAY_STANDUP_TASK" \
     --arg owner "$EXPECTED_OWNER_REV" \
     '{check:"project-probe",version:3,enabled:true,standup_task:$task,
       params:{probes:["claim-replay"],"claim-replay":{expected_owner_revision:$owner}}}')
   "$HOME/.local/bin/foundry" direct fitkit.configure "$replay_params"
   "$HOME/.local/bin/foundry" direct fitkit.status '{"check":"project-probe"}'
   ```
   Record the plan and delivered commit through `plan` and `installed`.
   Compare `current-state` in `fitkit.status` with the fresh fact and record it
   as `measurement_observed` before transitioning `observed`. Review the
   baseline and transition `baselined` with its evidence. Foundry starts
   enforcement when the workflow is `closed/active`.

A matching fresh pass is green. A comparable mismatch is red. A missing,
stale, wrong-revision, unavailable, or zero-coverage fact emits amber on the
same subject. When Foundry has no usable `code.head`, the probe reports
unavailable coverage and preserves the prior measurement and findings.

Foundry supplies the expected checker revision from `code.head`. When main
advances, including a documentation-only push, fast-forward mini's checker
checkout and run the existing job once to publish a fact for the new head.
Update `expected_owner_revision` when the serving daemon changes. The checker
checkout and the serving owner can be on different revisions.
