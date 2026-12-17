#!/usr/bin/env python3
"""
Reusable Proxmox VE (PVE) Real-OS E2E Lifecycle Orchestrator for Dive Makeup QA.

Safety & Infrastructure Isolation Invariants:
  - Fail-closed VMID allowlist & protected-VMID deny-list configured strictly via environment
    variables or CLI flags (zero private lab hostnames or VMIDs hardcoded in source).
  - Refuses to start, stop, or inspect any VMID outside the explicit allowlist or inside the
    protected deny-list.
  - Ephemeral QA visibility binaries (-tags qa_visible_for_blackbox) stay strictly inside OS temp
    directories and are NEVER packaged or copied into dist/.

Environment variables:
  PVE_WIN_SSH            SSH command or wrapper for the Windows PVE host (e.g. "ssh pve-win")
  PVE_MAC_SSH            SSH command or wrapper for the macOS PVE host (e.g. "ssh pve-mac")
  PVE_MAC_GUEST_SSH      SSH command for the macOS guest VM (e.g. "ssh macos-qa")
  PVE_PROTECTED_VMIDS    Comma-separated protected VMIDs to never touch (default: "100,101,102,103,110")
  PVE_ALLOWED_WIN_VMIDS  Comma-separated explicitly allowed Windows QA VMIDs (required for win11)
  PVE_ALLOWED_MAC_VMIDS  Comma-separated explicitly allowed macOS QA VMIDs (required for macos)
"""

from __future__ import annotations

import argparse
import os
import shlex
import subprocess
import sys
import time


def parse_vmid_set(raw: str) -> frozenset[int]:
    out: set[int] = set()
    for part in raw.split(","):
        s = part.strip()
        if s:
            out.add(int(s))
    return frozenset(out)


def ssh_cmd(prefix: str, remote_cmd: str) -> list[str]:
    if not prefix.strip():
        raise SystemExit("REFUSED: required PVE SSH command is not configured (set PVE_WIN_SSH / PVE_MAC_SSH / PVE_MAC_GUEST_SSH)")
    return shlex.split(prefix) + [remote_cmd]


def run_cmd(cmd: list[str], check: bool = True) -> subprocess.CompletedProcess:
    print(f"[pve-e2e] $ {' '.join(cmd)}", flush=True)
    return subprocess.run(cmd, check=check)


def assert_vmid_allowed(role: str, vmid: int, protected: frozenset[int], allowed: frozenset[int]) -> None:
    if vmid in protected:
        raise SystemExit(f"REFUSED: {role} VMID {vmid} is in protected deny-list {sorted(protected)}")
    if not allowed or vmid not in allowed:
        raise SystemExit(f"REFUSED: {role} VMID {vmid} is not in explicit QA allowlist {sorted(allowed)}")


def start_win_vm(win_ssh: str, vmid: int, wait_s: int = 45) -> None:
    run_cmd(ssh_cmd(win_ssh, f"qm start {vmid} 2>&1 || true; qm status {vmid}"))
    deadline = time.time() + wait_s
    while time.time() < deadline:
        cp = subprocess.run(
            ssh_cmd(win_ssh, f"qm guest cmd {vmid} ping >/dev/null 2>&1 && echo READY"),
            capture_output=True,
            text=True,
        )
        if "READY" in cp.stdout:
            print(f"[pve-e2e] Windows VM {vmid} QGA READY", flush=True)
            return
        time.sleep(3)
    raise RuntimeError(f"Windows VM {vmid} QGA did not become ready within {wait_s}s")


def stop_win_vm(win_ssh: str, vmid: int) -> None:
    run_cmd(
        ssh_cmd(win_ssh, f"qm shutdown {vmid} --timeout 60 || qm stop {vmid} --timeout 30; qm status {vmid}"),
        check=False,
    )


def start_mac_vm(mac_ssh: str, guest_ssh: str, vmid: int, wait_s: int = 90) -> None:
    run_cmd(ssh_cmd(mac_ssh, f"sudo /usr/sbin/qm start {vmid} 2>&1 || true; sudo /usr/sbin/qm status {vmid}"))
    deadline = time.time() + wait_s
    while time.time() < deadline:
        cp = subprocess.run(ssh_cmd(guest_ssh, "echo READY"), capture_output=True, text=True)
        if "READY" in cp.stdout:
            print(f"[pve-e2e] macOS VM {vmid} SSH READY", flush=True)
            return
        time.sleep(4)
    raise RuntimeError(f"macOS VM {vmid} SSH did not become ready within {wait_s}s")


def stop_mac_vm(mac_ssh: str, guest_ssh: str, vmid: int) -> None:
    if guest_ssh.strip():
        subprocess.run(ssh_cmd(guest_ssh, "sudo shutdown -h now 2>/dev/null || true"), check=False)
        time.sleep(8)
    run_cmd(
        ssh_cmd(
            mac_ssh,
            f"sudo /usr/sbin/qm shutdown {vmid} --timeout 45 || sudo /usr/sbin/qm stop {vmid} --timeout 30; sudo /usr/sbin/qm status {vmid}",
        ),
        check=False,
    )


def main() -> int:
    parser = argparse.ArgumentParser(description="Dive Makeup PVE Real-OS QA Lifecycle Orchestrator")
    parser.add_argument("--action", choices=["status", "start", "stop"], default="status")
    parser.add_argument("--target", choices=["win11", "macos", "both"], default="both")
    parser.add_argument("--win-vmid", type=int, default=0)
    parser.add_argument("--mac-vmid", type=int, default=0)
    parser.add_argument("--win-pve-ssh", default=os.environ.get("PVE_WIN_SSH", ""))
    parser.add_argument("--mac-pve-ssh", default=os.environ.get("PVE_MAC_SSH", ""))
    parser.add_argument("--mac-guest-ssh", default=os.environ.get("PVE_MAC_GUEST_SSH", ""))
    parser.add_argument("--protected-vmids", default=os.environ.get("PVE_PROTECTED_VMIDS", "100,101,102,103,110"))
    parser.add_argument("--allowed-win-vmids", default=os.environ.get("PVE_ALLOWED_WIN_VMIDS", ""))
    parser.add_argument("--allowed-mac-vmids", default=os.environ.get("PVE_ALLOWED_MAC_VMIDS", ""))
    args = parser.parse_args()

    protected = parse_vmid_set(args.protected_vmids)
    allowed_win = parse_vmid_set(args.allowed_win_vmids)
    allowed_mac = parse_vmid_set(args.allowed_mac_vmids)

    if args.target in ("win11", "both"):
        assert_vmid_allowed("win11", args.win_vmid, protected, allowed_win)
    if args.target in ("macos", "both"):
        assert_vmid_allowed("macos", args.mac_vmid, protected, allowed_mac)

    if args.action == "status":
        if args.target in ("win11", "both"):
            run_cmd(ssh_cmd(args.win_pve_ssh, f"qm status {args.win_vmid}"))
        if args.target in ("macos", "both"):
            run_cmd(ssh_cmd(args.mac_pve_ssh, f"sudo /usr/sbin/qm status {args.mac_vmid}"))
        return 0

    if args.action == "start":
        if args.target in ("win11", "both"):
            start_win_vm(args.win_pve_ssh, args.win_vmid)
        if args.target in ("macos", "both"):
            start_mac_vm(args.mac_pve_ssh, args.mac_guest_ssh, args.mac_vmid)
        return 0

    if args.action == "stop":
        if args.target in ("win11", "both"):
            stop_win_vm(args.win_pve_ssh, args.win_vmid)
        if args.target in ("macos", "both"):
            stop_mac_vm(args.mac_pve_ssh, args.mac_guest_ssh, args.mac_vmid)
        return 0

    return 0


if __name__ == "__main__":
    sys.exit(main())
