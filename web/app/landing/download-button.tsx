"use client";

import { useEffect, useState } from "react";

type Apk = {
  abi: string;
  href: string;
  size: string;
  bytes: string;
  sha256: string;
};

// Per-ABI split APKs, arm64 first (most modern phones). Verified
// 2026-11-21 with aapt2 (package app.vyro, version 0.7.12, label
// "Safari"; live API https://vyro-api-wf4b.onrender.com present in
// each APK's own libapp.so, no dev URL; CAMERA + RECORD_AUDIO +
// FOREGROUND_SERVICE + FOREGROUND_SERVICE_MICROPHONE +
// FOREGROUND_SERVICE_CAMERA + MODIFY_AUDIO_SETTINGS present;
// release-signed with the Safari Release cert, SHA-256
// 9368f4db62b68230946883a146dabd06a2437cf25e01a85206b5be70087ab077).
// Rebuilt 2026-11-21 — v0.7.12: Assistant and Chats UI polish
// (natural Assistant intro, short input hint, brighter search
// placeholder, Persian Chats labels) + ChatGPT visual-review
// follow-ups (joined intro word, shorter Persian hint, darker
// Chats headings in light mode; no blocking issues in final review).
// Rebuilt again 2026-11-21 (same 0.7.12): Assistant intro word now
// uses ZWNJ half-spaces (ChatGPT rebuilt-APK review); new APK hashes.
// Rebuilt 2026-11-23 — v0.7.13: two-phone live delivery fix (server
// delivers to all connected devices + chat_created; app subscribes/
// refreshes, WS reconnect with backoff) + username search strips
// leading @ + download defaults to armeabi-v7a when ABI detection is
// inconclusive; ChatGPT review: no confirmed defects, packaging PASS.
// Rebuilt 2026-11-25 — v0.7.14: all 13 defects from the 0.7.13
// needle-tip bug hunt fixed (newest-50 message paging + load-more,
// login rate limit by real client IP, duplicate-DM prevention, poll
// singular option_index, reply validation, emails removed from public
// user search, /api/chats limit/offset, full @-strip, 4096-char cap,
// single-emoji reactions, self-DM rejected, WS error events) +
// download-page sizes/date fixed; ChatGPT review: identity, signing,
// permissions and native libraries PASS, no confirmed defect.
// Rebuilt 2026-11-26 — v0.7.15: About shows the real version (was
// hardcoded 0.7.12); typing indicator shows the display name, not the
// raw user ID.
// Rebuilt 2026-11-28 — v0.7.16: honest code_sent (code really sends
// before the app says sent); code auto-submits at 6 digits; code field
// digits-only; full last-seen date in DM headers.
const apks: Apk[] = [
  {
    abi: "arm64-v8a",
    href: "/downloads/safari-0.7.16-arm64-v8a.apk",
    size: "35.3 MB",
    bytes: "35,340,504 bytes",
    sha256:
      "b79b337a1c4e1aa325db8b5f0a10d159020e0c7ae84363668ff0a82c9b5727a5",
  },
  {
    abi: "armeabi-v7a",
    href: "/downloads/safari-0.7.16-armeabi-v7a.apk",
    size: "28.5 MB",
    bytes: "28,467,919 bytes",
    sha256:
      "961c774906e91a2d01f33184a4f32800d7d6c2f44dc355469f56946e1a0f4951",
  },
  {
    abi: "x86_64",
    href: "/downloads/safari-0.7.16-x86_64.apk",
    size: "37.9 MB",
    bytes: "37,884,886 bytes",
    sha256:
      "c4d8a394b6bd623db47254bcc1069e739acd301bfb015cde6d20417fd867bad9",
  },
];

// Dark premium styling (2026-11-16 redesign): cyan-to-blue gradient
// button with glow, dark glass card. Functionality unchanged: exactly
// ONE auto-detected APK link, SHA-256 shown for verification.
const buttonStyle: React.CSSProperties = {
  background: "linear-gradient(90deg,#22d3ee,#2563eb 55%,#7c3aed)",
  color: "#fff",
  padding: "16px 32px",
  borderRadius: 999,
  textDecoration: "none",
  fontWeight: 800,
  fontSize: 17,
  display: "inline-block",
  boxShadow:
    "0 16px 34px rgba(37,99,235,0.5), 0 0 24px rgba(34,211,238,0.35)",
};

// Detect the visitor's phone processor (ABI) from the browser, so the
// page shows exactly ONE download button for their own phone — nobody
// has to choose between APKs. Safe default is armeabi-v7a when
// detection is inconclusive: the 32-bit build installs and runs on
// 64-bit Android too, so it can never fail to install, while an
// arm64 default hands 32-bit phones (e.g. Galaxy A10s) a build that
// cannot install at all.
function detectAbiFromUserAgent(): string {
  if (typeof navigator === "undefined") return "armeabi-v7a";
  const ua = navigator.userAgent || "";
  if (/aarch64|arm64/i.test(ua)) return "arm64-v8a";
  if (/x86_64|amd64|win64|wow64|x64/i.test(ua)) return "x86_64";
  if (/armv7|armeabi/i.test(ua)) return "armeabi-v7a";
  return "armeabi-v7a";
}

export default function DownloadButton({
  strings,
}: {
  strings: {
    forYourPhone: string;
    detected: string;
    downloadButton: string;
    verify: string;
  };
}) {
  const [abi, setAbi] = useState("armeabi-v7a");

  useEffect(() => {
    const uaData = (
      navigator as unknown as {
        userAgentData?: {
          getHighEntropyValues: (
            hints: string[]
          ) => Promise<{ architecture?: string; bitness?: string }>;
        };
      }
    ).userAgentData;
    if (uaData?.getHighEntropyValues) {
      uaData
        .getHighEntropyValues(["architecture", "bitness"])
        .then((d) => {
          if (d.architecture === "arm") {
            setAbi(d.bitness === "32" ? "armeabi-v7a" : "arm64-v8a");
          } else if (d.architecture === "x86") {
            setAbi("x86_64");
          } else {
            setAbi(detectAbiFromUserAgent());
          }
        })
        .catch(() => setAbi(detectAbiFromUserAgent()));
    } else {
      setAbi(detectAbiFromUserAgent());
    }
  }, []);

  const apk = apks.find((a) => a.abi === abi) ?? apks[0];

  return (
    <section
      style={{
        border: "1px solid rgba(34,211,238,0.35)",
        borderRadius: 20,
        padding: 20,
        background:
          "linear-gradient(160deg, rgba(255,255,255,0.09), rgba(255,255,255,0.03))",
        marginBottom: 16,
        boxShadow:
          "0 24px 48px rgba(0,0,0,0.45), inset 0 1px 0 rgba(255,255,255,0.14)",
      }}
    >
      <p
        style={{
          margin: "0 0 4px",
          fontSize: 18,
          fontWeight: 700,
          color: "#f1f5f9",
        }}
      >
        {strings.forYourPhone}
      </p>
      <p style={{ margin: "0 0 12px", color: "#94a3b8", fontSize: 14 }}>
        {strings.detected} {apk.abi} · Size: {apk.size} ({apk.bytes})
      </p>
      <p style={{ margin: "0 0 12px" }}>
        <a href={apk.href} style={buttonStyle} className="safari-btn">
          {strings.downloadButton}
        </a>
      </p>
      <p style={{ margin: "0 0 4px", fontSize: 13, color: "#cbd5e1" }}>
        {strings.verify}
      </p>
      <code
        style={{
          display: "block",
          fontSize: 12,
          wordBreak: "break-all",
          background: "#0b1220",
          border: "1px solid #1e293b",
          borderRadius: 8,
          padding: 10,
          color: "#7dd3fc",
        }}
      >
        {apk.sha256}
      </code>
    </section>
  );
}
