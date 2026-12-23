# 0018. Python 3.13 with uv, one repository

## Status
Superseded by 0355

## Date
2026-11-28

## Context
The challenge asks for one submission with one README. The analysis needs tree-sitter parsers for Java and TypeScript. The dashboard is a separate program.

## Decision
- Python 3.13, managed with `uv` (`requires-python >= 3.13`). Python 3.12 was the fallback if the tree-sitter packages failed.
- Runtime dependencies: typer, pydantic, pyyaml, networkx, tree-sitter with the Java and TypeScript grammars, anthropic, httpx. Dev: pytest, ruff.
- One repository:
  - `src/checky`: the Python code
  - `dashboard`: the Next.js dashboard
  - `config`: `repos/*.yaml`, `ranking.yaml`, `personas.yaml`
  - `results/<repo>`: the exported results
  - `tests`, `docs/adr`

## Consequences
- One clone gives code, configuration, results and dashboard.
- `uv sync` and `uv run checky` are the only setup steps for the Python side.

## Alternatives rejected
None named in the build plan.
