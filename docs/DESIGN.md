# Dive Makeup Design System (`Glacier Ceramic & Liquid Glass`)

## 1. Visual Philosophy

Dive Makeup is a calm, luminous native desktop companion built on **MyGo v1.0 Native GPU UI**. Its visual identity follows **Glacier Ceramic & Liquid Glass** — pairing abundant ceramic light surfaces (`#F4F8FD` / `#FFFFFF`) with real GPU-accelerated Liquid Glass floating surfaces (`github.com/egoist/mygo/plugins/glass`) and a living cyan-cobalt optical voice orb (`#38BDF8 → #0284C7 → #2563EB`).

- **Light-First Ceramic Craft**: Default theme is crisp, airy daylight Glacier Ceramic (zero heavy dark boxes). Users can switch cleanly between **Light**, **Dark**, and **System** in Control Center -> General.
- **Zero Small-Text Clutter**:
  - Eliminate engineering jargon and parenthetical disclaimers (`BYOK`, `DNS label`, `config.json`, raw enum names like `unknown`/`mock`/`cn`).
  - Maintain a strict 3-tier type scale: Page Title (`20px` Semibold), Section Title (`13px` Semibold), Body/Control (`14px` Regular/Medium), with `12px` reserved strictly for concise status pills and keyboard caps.
  - Show only contextually relevant controls (progressive disclosure: selecting Offline Practice hides cloud region/key inputs; secondary LiveBar actions live cleanly inside the `•••` popover).
  - Reserve generous whitespace (`24–28px` canvas margin, `18–20px` card padding, `12–20px` vertical rhythm).

## 2. Semantic Tokens (`internal/ui/theme.go`)

| Token | Glacier Light (Default) | Deep Glacier (Dark) | Role |
| --- | --- | --- | --- |
| `Canvas` | `#F4F8FD` | `#0B1220` | Primary window canvas |
| `Sidebar` | `#EBF2FA` | `#0F172A` | Control Center left navigation well |
| `Surface` | `#FFFFFF` | `#162033` | Elevated cards & form panels |
| `SurfaceSubtle` | `#F1F6FC` | `#1E293B` | Segmented wells, icon badges, keycaps |
| `Border` | `#DCE6F2` | `#243247` | Hairline 1px card & divider stroke |
| `Accent` | `#0284C7` → `#2563EB` | `#38BDF8` → `#3B82F6` | Primary CTAs, selected outlines, orb |
| `InkPrimary` | `#0F172A` | `#F8FAFC` | Headings & primary control labels |
| `InkSecondary` | `#475569` | `#CBD5E1` | Section labels & subtitles |
| `InkMuted` | `#64748B` | `#94A3B8` | Placeholders, version tag, tertiary actions |
| `StatusOK` | `#ECFDF5` / `#059669` | `rgba(16,185,129,0.18)` / `#34D399` | Granted, listening, passed |
| `StatusWarn` | `#FFFBEB` / `#D97706` | `rgba(245,158,11,0.18)` / `#FBBF24` | Restart required, paused, warning |
| `StatusDanger` | `#FEF2F2` / `#DC2626` | `rgba(239,68,68,0.18)` / `#F87171` | Stop, safety pause, error |

## 3. Core Surfaces

1. **Floating Single-Row LiveBar (`480×54` default)**: Translucent Liquid Glass capsule with living Glacier Orb + concise status (drag region), single primary CTA pill (`Start Live` / `Hold to Talk` / `Stop`), circular Type icon button, and `•••` popover menu. Dynamically expands with smooth frosted AI subtitle or compact issue card — zero idle click-trap.
2. **Unified Control Center (`780×560`)**: macOS System Settings architecture with a `200px` 6-item icon sidebar (`General`, `Models & Keys`, `Screen & Permissions`, `Voice`, `Privacy & Budget`, `Practice & Replay`) so every setting, permission check, display selector, shortcut guide, and sandbox lives in one obvious home.
3. **Minimalist Onboarding Wizard (`640×480`)**: Top 4-segment progress bar, centered 60px Living Glacier Orb, single centered white focus card, and one unmistakable primary CTA.
4. **QuickInput Command Bar (`520×68`)**: Centered Spotlight-style frosted glass command bar with glowing sky rim, brand lens icon, `↵` send pill, and `Esc` keycap.
5. **Replay & Sandbox Preview**: Unified into the same Glacier Ceramic light language with crisp borders and zero harsh dark chrome.

## 4. Accessibility, Motion & Security Invariants

- Every animated orb/wave respects both OS `Painter.ReduceMotion()` and the user's Control Center `Reduce Motion` toggle.
- `plugins/glass` automatically degrades to crisp opaque ceramic surfaces when OS Reduce Transparency is enabled.
- All security boundaries (`AGENTS.md` §2–§3: Zero-MyGo Core, M1 Read-Only AST Gates, `SetContentProtection(true)` on every UI window, UI main-thread Signal writes) remain strictly enforced.
