---
name: principle-guard-the-context-window
description: "Apply when context is filling up: large outputs, long files, repeated reads, fan-out planning. Route bulk to child agents (`hv spawn`); keep summaries in the main thread, not raw payloads."
disable-model-invocation: true
---

> Source: pstack (cursor/plugins@bf0c7cd, MIT, Copyright (c) 2026 Lauren Tan). See .agents/LICENSE-pstack in the hv repository. hv only adapted references to external skills.

# Guard the Context Window

**Why:** Context overflow degrades reasoning quality, creates compression artifacts, and halts progress.

**Pattern:**
- **Size phases and cap scope.** Limit files per phase, set turn budgets, account for mechanism costs.
