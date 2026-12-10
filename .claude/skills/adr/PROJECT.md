# shift2eu's own rules for the adr skill

The `adr` skill (`SKILL.md` beside this file) reads this file. It is not a skill of its own.

- The taxonomy structure is an architectural decision too: a change to it gets an ADR, like a new layer or
  port, a dependency or framework choice, a data format, the testing approach or tooling.
- A title as a decision reads like "Use a provider-neutral taxonomy for mapping".
- `make check` fails on a page the index in `docs/README.md` does not list, so step 3 is never skipped.
