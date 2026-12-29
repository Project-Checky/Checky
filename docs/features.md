# Switching features off

Checky runs everything by default. To leave something out, for example the team analysis, add it to `config/features.yaml`:

```yaml
off: [team, judgment]
```

`bin/checky catalog --features` shows all features, which of them call models, and where Checky looks for the file:

| Name | Feature |
|---|---|
| `drift` | Architecture drift |
| `decisions` | Architecture decisions |
| `briefing` | Daily briefing and insights |
| `judgment` | Model judgments |
| `github` | GitHub activity |
| `reviews` | Review depth |
| `team` | Team analysis. Needs `reviews` |
| `compare` | Before and after |
| `tests` | Test gaps |
| `api` | API surface |
| `scanners` | Scanner reports |
| `modules` | Module details |

You can also switch off plugins by their name. If a plugin needs a feature that is off, Checky prints a warning. Everything
else always runs.

Good to know:

- A change takes effect with the next round. Until then you still see the old results.
- Nothing is deleted. Old notes stay on the board and in backups, and downloaded data stays in the cache. To get rid of it,
  first run `checky rebuild <repo>`, which moves the old board into a backup. Then delete `$CHECKY_DATA/backup/<repo>` and
  `$CHECKY_DATA/github-cache/<repo>`.
- With `team` off, Checky no longer downloads comments. With `reviews` off, it downloads neither reviews nor comments.
- Other features may use the data of the one you switch off. They run again without it, which can cause new model calls once.
- The setting applies to all repositories.

`CHECKY_FEATURES` names another file. In the Docker image it is `/data/features.yaml`, so both containers use the same one.
