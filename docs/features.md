# Switching features off

Checky runs everything by default. If you do not want a part of it, for example the team analysis, name it in
`config/features.yaml`:

```yaml
off: [team, judgment]
```

`bin/checky catalog --features` lists what you can switch off, what calls models, and which file is read:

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

Plugins from `plugins.yaml` can be switched off by their name too. If a plugin needs a feature that is off, Checky says so. Everything else belongs to the core and always runs.

Good to know:

- A change takes effect with the next round. Until then the old results stay visible.
- Nothing is deleted. Old notes stay on the board and in backups, and downloaded data stays in the cache. To get rid of it,
  first run `checky rebuild <repo>`, which moves the old board into a backup. Then delete `$CHECKY_DATA/backup/<repo>` and
  `$CHECKY_DATA/github-cache/<repo>`.
- With `team` off, Checky no longer downloads comments. With `reviews` off, it downloads neither reviews nor comments.
- Other features then have less to work with. That can cause new model calls once, because their input changed.
- The setting applies to all repositories.

`CHECKY_FEATURES` names another file. In the Docker image it is `/data/features.yaml`, so both containers use the same one.
