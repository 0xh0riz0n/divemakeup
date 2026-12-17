# Dive Makeup M1 — Microsoft Store & Platform Privacy / AI Disclosure Draft (Policy 7.20 Alignment)

## 1. Product Mode & Permission Scope (M1 Read-Only Tutor)
- **Read-Only Guarantee**: Dive Makeup M1 is a strictly read-only real-time visual & voice tutoring companion. It draws non-interactive visual annotations on transparent click-through overlays and **never** injects mouse clicks, keyboard strokes, focus changes, or system automation.
- **Minimal Permissions**:
  - **Screen Recording**: Required only when live desktop observation is explicitly enabled by the user. Never active during offline practice sandboxes.
  - **Microphone**: Strictly optional. Users can use text input at any time without granting microphone access. System audio loopback capture is disabled and blocked by compile-time AST gates.
  - **Prohibited in M1**: Accessibility, Input Monitoring, Apple Events, and UI Automation write APIs are NOT linked or requested in M1.

## 2. Outbound Data Disclosure & BYOK Recipients
- **Local-First / BYOK**: Dive Makeup requires no Dive Makeup cloud account and transmits zero telemetry or media to Dive Makeup servers.
- **User-Selected Endpoints Only**: When the user explicitly configures a Bring-Your-Own-Key (BYOK) provider, outbound screen snapshots (privacy-filtered JPEG within configured byte caps) and optional push-to-talk / opt-in hands-free audio are transmitted **only** to official verified `wss://` endpoints:
  - Alibaba Cloud Model Studio (`wss://{WorkspaceId}.{cn-beijing|ap-southeast-1}.maas.aliyuncs.com/api-ws/v1/realtime`)
  - Google AI Studio Gemini Live (`wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent`)
- **Offline Sandboxes**: Zero network traffic; all 3 practice sandboxes (`flyer_annotate`, `guide_finder`, `mock_form`) run 100% locally.

## 3. Non-Disableable Privacy Hard Floors
- **Automatic Safety Pause**: Outbound screen capture and microphone transmission halt immediately (`SafetyStop`) whenever a password manager, OS lock/authentication/UAC/SecureInput screen, or protected terminal window is foreground or modal.
- **Explicit Multi-Display Opt-In**: Only displays explicitly authorized by the user are captured. Disconnecting or unchecking the last authorized display fails closed to `ShareDisabled`.
- **Own-Window Exclusion**: All Dive Makeup windows (`LiveBar`, `Overlay`, `QuickInput`, `Settings`, `Onboarding`) enable `SetContentProtection(true)` (`WDA_EXCLUDEFROMCAPTURE` on Windows 10 2004+ / `SCContentFilter` exact WindowID exclusion on macOS) plus `OwnWindowRegions` masking fallback and automatic self-pollution detection.

## 4. Credential & Local Storage Hygiene
- API keys are stored exclusively in the OS credential store (Windows Credential Manager / macOS Keychain) under service ID `com.webcasa.divemakeup`.
- `config.json` and `onboarding.json` use atomic `0600` writes and strictly reject any inline secret/token/key fields fail-closed.
- No raw screenshots, audio recordings, or transcripts are saved to disk by default in M1.

## 5. User Control & Instant Interruption
- Users can interrupt any reply (`Pause/Interrupt`) or end the session completely (`End Session` / global emergency shortcut / tray menu) at any time, immediately muting audio, clearing all overlays, and closing provider connections.
- Global toggle-to-talk enforces a user-configurable safety timeout (5–120s, default 45s) that strictly **aborts** without submitting a paid turn.
