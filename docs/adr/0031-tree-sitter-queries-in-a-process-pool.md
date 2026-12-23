# 0031. Parse with tree-sitter queries in a process pool

## Status

Accepted. Refined by 0322 (the texts call the number of a file functions plus decision points). Superseded in part by 0355.

## Date

2026-11-28

## Context

Stage 1 must read up to 2.7 million lines of Java per snapshot (Hadoop), twice, in minutes.
Walking every syntax node in Python is too slow. Two snapshots share most of their files.

## Decision

- `parse.treesitter` uses py-tree-sitter 0.27 with `tree_sitter_java` and `tree_sitter_typescript`
  (grammars `typescript` and `tsx`). One query per grammar captures imports, types, functions,
  decision points and type names. The tree is walked in C. Python only sees the captured nodes.
- Blobs are read with `GitRepo.read_blob` and parsed in a `multiprocessing` pool (spawn, at most
  12 workers, chunks of 100 blobs). Each worker opens its own `GitRepo`. Below 400 blobs the
  pool is skipped.
- A module-level dictionary keyed by grammar and blob hash keeps the result for the program run.
  A blob that both snapshots share is parsed once. The key is the content, so this is no hidden state.
- Definitions: `loc` counts non-blank lines. The complexity of a function is 1 plus its decision
  points (`if`, loops, `catch`, ternary, `case`, `&&`, `||`, and `??` in TypeScript), counted for the
  innermost function. The complexity of a file is the number of functions plus all decision points.
- `refs` (Java) are capitalised names used as a type, as the target of a static call or field
  access, in a method reference or as an annotation. The tail of a qualified name is left out.
- The line of an import is the line where the statement starts. A Java import that is split
  across lines also carries `lines`, the line of each name segment. The resolver cites the line
  of the segment that names the type.
- A file with syntax errors is still used and counted in `syntax_errors`. `failed` counts files
  that could not be read or parsed at all.

## Consequences

- Run times are in the stage 1 report: seconds per snapshot, also for Hadoop.
- Type entries carry an extra field `qualified` (`Outer.Inner`), which the resolver needs for
  imports of nested types. TypeScript imports carry an extra field `kind` (import, export, dynamic).
- Comments and strings never produce a type name, because the names come from the syntax tree.

## Alternatives rejected

- Regular expressions over the source: fast, but they read comments and strings as code.
- A tree walk in Python: about one Python call per node, too slow for Hadoop.
- A cache on disk: a second store next to the board, not needed at these run times.
