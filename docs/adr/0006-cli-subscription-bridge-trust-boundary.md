# ADR-0006: Official CLI Subscription Bridge Trust Boundary (`cmd/dive-runtime` Only)

- **Status**: Accepted (`v0.3.0`, Phase 1)
- **Context**: Users with existing ChatGPT Plus/Pro or Claude Pro/Max subscriptions want optional zero-API-key planner access via the officially installed `codex` or `claude` CLI tools without violating vendor ToS or reverse-engineering private undocumented consumer endpoints.
- **Threat Model**: Screen content and window titles are **untrusted input** susceptible to indirect prompt injection. General-purpose coding CLIs (`codex`, `claude`) ship with file-write, shell-execution, and web-access tools enabled by default. Passing untrusted desktop observations into an unconstrained CLI would convert prompt injection into arbitrary local code execution (RCE).

## Decision

1. **Strict Process & Binary Isolation**:
   - All CLI subscription bridge code MUST reside exclusively in `./cmd/dive-runtime` (never inside `./cmd/dive`, `./internal/ui`, `./internal/config`, `./internal/media`, `./internal/decision`, or any `PURE_CORE_PATTERNS` package).
   - `./cmd/dive` MUST NEVER transitively import `os/exec` (enforced across every release target by Gate `Gate2-NoExec` in `scripts/check_gates.sh`).
   - CLI bridges NEVER acquire OS write leases directly; they only propose structured text/action plans back into `cmd/dive-runtime`, which routes every OS write through `SafetyBroker` + independent `cmd/dive-approval`.

2. **Mandatory Tool-Disabling & Fail-Closed Capability Probe**:
   - **Codex CLI (`codex app-server --stdio`)**: Must launch with explicit read-only sandbox flags (`sandbox: "read-only"`, `web_search: "disabled"`, `features.shell_tool: false`, `features.apps: false`) and strip all API keys from the child environment.
   - **Claude CLI (`claude`)**: Before any invocation, `cmd/dive-runtime` MUST probe `claude --help` to confirm the installed binary supports `--tools` (and `--permission-mode`). If unsupported or indeterminate, the bridge MUST **fail closed** and refuse to start. Invocations MUST pass `--print --tools "" --permission-mode plan --output-format json`.
   - **Private Undocumented Endpoints Forbidden**: Calling reverse-engineered consumer endpoints (e.g., `chatgpt.com/realtime/sd` or `backend-api/codex/responses`) is strictly prohibited under Clean-Room & vendor-compliance policy.

3. **Environment, Working Directory & Output Hygiene**:
   - Child processes MUST be launched with `minimalChildEnv()` stripping all `*_API_KEY`, `*_TOKEN`, `*_SECRET`, `OPENAI_*`, `ANTHROPIC_*`, `GEMINI_*`, `QWEN_*`, and `CF_*` environment variables while retaining only minimal OS locale/home/path variables needed by the CLI's own authenticated session.
   - Child working directory MUST be set to a dedicated empty read-only directory (`0500` on Unix) so accidental relative-path writes fail at the OS layer.
   - Outbound screenshot deduplication uses SHA-256 digests so unchanged frames are never re-sent; child stdout/stderr are strictly length-bounded and parsed as structured JSON with zero raw secret logging.

## Consequences

- `cmd/dive` remains 100% pure read-only with zero `os/exec` transitive dependencies.
- Subscription CLI users gain a safe, vendor-compliant planner path while indirect prompt injection cannot escalate into shell or filesystem execution.
