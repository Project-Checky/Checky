## Models and cost

Thinkers reach paid models only through `rc.Models`. `CHECKY_LLM_MODE` or `checky run --llm` sets the mode: `off` skips model thinkers, `fake` returns the answer each thinker builds itself (tests, runs without a key), `live` calls Claude and Jev. Default: `live` when a key is set, else `off`.

| Variable | Meaning | Default |
|---|---|---|
| `ANTHROPIC_API_KEY`, `ANTHROPIC_BASE_URL` | key and endpoint for Claude | `https://api.anthropic.com` |
| `CHECKY_CLAUDE_MODEL` | one Claude model for every thinker. Overrides `claude_models` in `config/models.yaml` | not set |
| `CHECKY_CLAUDE_EFFORT` | effort when a thinker names none and `claude_efforts` has no line for it | the model's own effort |
| `TYPESAFE_API_KEY`, `TYPESAFE_BASE_URL` | key and endpoint for Jev | `https://api.typesafe.ai` |
| `CHECKY_JEV_MODEL`, `CHECKY_JEV_PATH` | Jev model and request path | `jev-latest`, `/v1/systemone` |
| `CHECKY_JEV_PARALLEL`, `CHECKY_CLAUDE_PARALLEL` | requests of one run to Jev and to Claude that are open at the same time. 1 sends them one after the other | 8 |
| `CHECKY_BUDGET_ANTHROPIC_USD`, `CHECKY_BUDGET_TYPESAFE_USD` | budget per provider in USD | 50, 10 |
| `CHECKY_BUDGET_ANTHROPIC_PER_DAY_USD`, `CHECKY_BUDGET_TYPESAFE_PER_DAY_USD` | budget per provider and UTC day in USD, for `checky watch` | no limit per day |
| `CHECKY_REVIEW_APPLY` | when the analysis follows a verdict on a decision: `later` (with `checky apply-reviews`, the button on the page or the next run) or `now` | `later` |
| `CHECKY_REVIEW_USAGE_LOG`, `CHECKY_REVIEW_BUDGET_ANTHROPIC_PER_DAY_USD`, `CHECKY_REVIEW_BUDGET_TYPESAFE_PER_DAY_USD` | usage log and budget per provider and UTC day for what follows a verdict (`checky review`, `checky apply-reviews`), instead of the general ones | the general log and budgets |
| `CHECKY_USAGE_LOG`, `CHECKY_PRICES` | usage log, price set in `config/models.yaml` | `<data dir>/llm-usage.jsonl`, `direct` |
| `CHECKY_LLM_CACHE` | folder of the kept answers of live models, or `off` | `<data dir>/llm-answers` |

Model per thinker: the section `claude_models` of `config/models.yaml` names the Claude model per thinker id, and `default` for every thinker without a line. The default is `claude-haiku-5-5`, and `judge.finding`, `topic.cluster` and `adr.retro` use `claude-sonnet-5-5` (the reasons are in `docs/adr/0196` and `docs/adr/0232`). `briefing.today` uses `claude-sonnet-5-5` too: it asks once per role and comparison, and only when the facts changed (`docs/adr/0253`). On the server it uses `claude-opus-5-5` (`deploy/models.yaml`, which the image copies over `config/models.yaml`), with no effort line, so its six calls per new head stay fast. The facts change with a new commit, not with each new issue (`docs/adr/0252`). To judge findings with another model, change that one line. Only that thinker then asks again, the others keep their runs and their notes. `CHECKY_CLAUDE_MODEL` overrides the whole section. Jev has one model for all thinkers (`CHECKY_JEV_MODEL`). `bin/checky usage` prints the models the next run uses. `box.explain` is no thinker: `checky explain` asks it for the line Checky says at a box, with Opus at effort low in both files (`docs/adr/0305`). `chat.quick` is no thinker either: `checky chat` asks it for the quick answer of Checky's chat when the full answer fails, with Opus at effort low in both files (`docs/adr/0310`).

`tone.comment` asks Jev the tone of sampled pull request comments, one small request per comment and at most `harmony.tone_sample_per_quarter` (400) comments per quarter (`docs/adr/0314`). It sends the cleaned text and the sort of comment, without login and without pull request number. An unchanged comment is never asked again, and the same text is asked once per run.

Effort per thinker: the section `claude_efforts` of `config/models.yaml` names an effort per thinker id, for example `judge.finding: xhigh`. A line wins over the effort the thinker names in its own call, and it is part of the model identity of that thinker only, so the other thinkers keep their answers. At `xhigh` and `max` a request gets at least 32,000 output tokens and 15 minutes, because thinking counts as output ([ADR 0226](adr/0226-an-effort-per-thinker-in-the-model-config.md)). To run one analysis with other models without changing the repository, copy `config/` and point `CHECKY_CONFIG` at the copy.

Every request writes one JSON line to the usage log: time, provider, model, purpose (the thinker id), tokens, cost in USD, status. No prompt text and no key is logged. Prices per model are in `config/models.yaml`. A model without a price is not called.

Before each request the gateway adds up the log. It stops with `llm.ErrBudgetExceeded` at 90% of the budget, and it refuses a request whose worst case (prompt size plus `max_tokens`) would cross that line. Requests in flight count with their worst case (`<log>.open`). `bin/checky usage` shows the totals per provider, model and purpose and what is left.

A budget per day is a second limit (`docs/adr/0240`): the cost of the log lines of the current UTC day plus every open reservation. A request whose worst case would cross it is refused. It has no 90% margin. A run it stops is partial or skipped, and the first round of the next day runs it again.

Requests to Jev at the same time: a decision thinker asks one item after the other, and each request waits for its answer. `rc.Models.JevAhead` sends the open requests of a run at once, at most 8 at the same time (`CHECKY_JEV_PARALLEL` sets another number), in mode `live` only. The answers come in where the thinker calls `Jev`, in the order of the calls, and usage is counted there, so notes, rejections and the stop at a budget are the same as before. Each request reserves and settles its own line in the usage log. An answer is kept as soon as it is in: a run that stops early has paid for the requests in flight, and the next run gets their answers without a request (docs/adr/0327).

Requests, retries and reservations: one reservation covers one request that is sent once. The client of the Anthropic SDK is built with `option.WithMaxRetries(0)`, so it never sends a request again by itself. The gateway does that itself, at most three tries per request, each with a new reservation and a line of its own in the log:

| What happened | Cost in the log | Then |
|---|---|---|
| answer with readable usage | the measured cost | the answer is used |
| answer without readable usage (status `usage_unreadable`) | the worst case | `llm.ErrRefused` |
| error answer 408, 409, 429 or 5xx | 0 | tried again after `retry-after`, else after 1 and 2 seconds |
| error answer 400, 413, 422 | 0 | `llm.ErrRefused` |
| any other error answer, for example 401 | 0 | `llm.ErrUnavailable` |
| no connection, the request was not sent (status `no_connection`) | 0 | tried again |
| sent, and no answer came back, for example a timeout (status `unknown`) | the worst case | tried again |

A request without an answer may still have been processed, so its worst case stays spent. The measured cost replaces the reserved amount only after the usage of the answer was read and checked. The gateway tries a Jev request again inside one reservation only after an error answer (429, 5xx), which is not billed. It does not send a Jev request again after a timeout.

Proxy: change only the environment. For the CHECK24 proxy set `ANTHROPIC_BASE_URL=https://llm.hackatum.check24.de/api/v1/proxy/anthropic/auto`, `CHECKY_ANTHROPIC_AUTH=bearer`, `TYPESAFE_BASE_URL=https://llm.hackatum.check24.de`, `CHECKY_JEV_PATH=/api/v1/proxy/typesafe/auto/decisions`, `CHECKY_JEV_MODEL=jev-1.14`, `CHECKY_PRICES=check24`, and put the proxy key in both key variables. An endpoint that rejects `output_config` gets the JSON schema in the prompt instead. Not tested against the proxy yet.

Model identity: the mode and the models a thinker gets are part of its input. The identity is `fake` in fake mode and `live:<Claude model of the thinker>:<effort>:<Jev model>` in live mode, for example `live:claude-haiku-5-5:low:jev-latest` (`default` stands for an effort that is not sent). It is part of the input set of every run of the thinker and of the keep key of its notes (`rc.Models.Identity()`). After a switch the thinker runs again and keeps no note of the other models. A switch back selects the earlier runs again and asks nothing. Another model for one thinker changes nothing for the others. Every run of a model thinker records its identity on the board. `relate.adr` writes relations only, so it reads from there which earlier answers the same models gave, and states only those again.

Calls without an answer: a refusal, a stop at `max_tokens`, an answer that is no valid JSON after one retry, an answer without readable usage, and a Jev answer that lacks an answer or has a value outside its range were paid for. They are in the usage log and in the token and cost sums of the run. The same holds when a spending limit stops the retry after a paid attempt (`llm.ErrBudgetExceeded`), and when the service fails after a paid attempt or after a request without an answer (`llm.ErrUnavailable`): the error carries what was paid or counted (`llm.PaidBy`), and the run adds it. An error answer (HTTP 400, 413, 422) is not billed and counts nothing.

A run of a model thinker that could not finish (a refused answer, a budget stop, a service error after the first note) has the status `partial`. Its output is shown, and the next `checky run` runs the thinker again for what is missing (docs/thinkers.md).

Typed questions for Jev (`rc.Models.Jev`, `llm.Question`): each question goes out as `{"type", "instructions", "criteria"}`. The gateway sends `criteria` as it is.

| Type | `criteria` | Answer |
|---|---|---|
| `noul` | `{"true": description, "false": description}` | `{"noul": probability}` |
| `choice` | `{option: description}` | `{"choice": option, "confidence"}` |
| `score` | `[description of level 0, description of level 1, ...]`, low to high | `{"score", "confidence"}`, levels count from 0 |

The gateway checks the values (`llm.CheckAnswers`): a `noul` and a `confidence` are finite numbers from 0 to 1, a `choice` is one of the options, a `score` is a finite number from 0 to the number of levels minus 1. Any other answer is `llm.ErrRefused`. It was billed all the same.

Kept answers: a live answer is kept as a file outside the board, named by the hash of its request: the mode and
the models of the thinker, the instructions, the input and the schema (`internal/llm/answers`). The same request
gets the kept answer without a call, with no tokens and no cost in the run. So a board that is rebuilt, and a
thinker that runs again because its code changed, pay only for requests that are new. A run that failed, or whose
output was refused in part, drops the answers it used: the next run asks anew. Fake answers are never kept. See
docs/adr/0316.
