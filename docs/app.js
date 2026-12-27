(() => {
  const repo = "PXR05/fto";
  const apiUrl = `https://api.github.com/repos/${repo}/releases/latest`;
  const fallbackReleaseUrl = `https://github.com/${repo}/releases/latest`;

  const splitEl = document.getElementById("dl-split");
  const heroBtn = document.getElementById("hero-dl-btn");
  const triggerBtn = document.getElementById("dl-picker-trigger");
  const panelEl = document.getElementById("dl-picker-panel");
  const pkgRow = document.getElementById("dl-pkg-row");
  const pkgGroup = document.getElementById("dl-pkg-group");
  const assetNameEl = document.getElementById("dl-asset-name");

  const osLabels = { windows: "Windows", macos: "macOS", linux: "Linux" };
  const archLabels = { amd64: "x64", arm64: "ARM64" };
  const pkgLabels = {
    installer: "installer",
    binary: "binary",
    deb: ".deb",
    rpm: ".rpm",
    appimage: "AppImage",
  };
  const pkgOptionsByOS = {
    windows: [
      { id: "installer", label: "Installer" },
      { id: "binary", label: "Binary" },
    ],
    macos: [
      { id: "installer", label: "Installer" },
      { id: "binary", label: "Binary" },
    ],
    linux: [
      { id: "deb", label: ".deb" },
      { id: "rpm", label: ".rpm" },
      { id: "appimage", label: "AppImage" },
      { id: "binary", label: "Binary" },
    ],
  };

  function defaultPkgFor(os, distro) {
    if (os === "linux") {
      if (["Ubuntu", "Debian", "Linux Mint", "Pop!_OS"].includes(distro)) return "deb";
      if (["Fedora", "openSUSE"].includes(distro)) return "rpm";
      return "binary";
    }
    return "installer";
  }

  function detectDistro(ua) {
    const map = [
      [/Ubuntu/i, "Ubuntu"],
      [/Debian/i, "Debian"],
      [/Fedora/i, "Fedora"],
      [/Arch/i, "Arch"],
      [/Manjaro/i, "Manjaro"],
      [/Mint/i, "Linux Mint"],
      [/Pop!_OS/i, "Pop!_OS"],
      [/openSUSE/i, "openSUSE"],
      [/NixOS/i, "NixOS"],
    ];
    for (const [re, name] of map) {
      if (re.test(ua)) return name;
    }
    return "";
  }

  function detectPlatform() {
    const ua = navigator.userAgent || "";
    const plat = navigator.platform || "";
    const isMobile = /Android|iPhone|iPad|iPod/i.test(ua);

    let os = "windows";
    let detected = false;
    let distro = "";
    if (!isMobile) {
      if (/Win/i.test(plat) || /Windows/i.test(ua)) {
        os = "windows";
        detected = true;
      } else if (/Mac/i.test(plat) || /Macintosh/i.test(ua)) {
        os = "macos";
        detected = true;
      } else if (/Linux|X11/i.test(plat) || /Linux/i.test(ua)) {
        os = "linux";
        detected = true;
        distro = detectDistro(ua);
      }
    }

    const isArm = /arm64|aarch64|armv8/i.test(ua) || /arm64|aarch64/i.test(plat);
    return { os, arch: isArm ? "arm64" : "amd64", pkg: defaultPkgFor(os, distro), distro, detected };
  }

  const state = detectPlatform();
  let userOverrode = false;
  let releaseAssets = [];

  function expectedFilename(os, arch, pkg) {
    if (os === "windows") {
      return pkg === "installer" ? `fto-windows-${arch}-setup.exe` : `fto-windows-${arch}.exe`;
    }
    if (os === "macos") {
      return pkg === "installer" ? `fto-darwin-${arch}.pkg` : `fto-darwin-${arch}`;
    }
    if (pkg === "deb") return `fto-linux-${arch}.deb`;
    if (pkg === "rpm") return `fto-linux-${arch}.rpm`;
    if (pkg === "appimage") return `fto-linux-${arch}.AppImage`;
    return `fto-linux-${arch}`;
  }

  function resolveAsset(os, arch, pkg) {
    const name = expectedFilename(os, arch, pkg);
    return releaseAssets.find((a) => a.name === name) || null;
  }

  function renderPkgButtons() {
    if (!pkgGroup) return;
    const options = pkgOptionsByOS[state.os] || pkgOptionsByOS.windows;
    if (!options.some((o) => o.id === state.pkg)) {
      state.pkg = defaultPkgFor(state.os, state.distro);
    }
    pkgGroup.innerHTML = "";
    for (const opt of options) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "seg-btn";
      btn.dataset.pkg = opt.id;
      btn.setAttribute("aria-pressed", String(opt.id === state.pkg));
      btn.textContent = opt.label;
      pkgGroup.appendChild(btn);
    }
  }

  function renderDownload() {
    if (!heroBtn || !panelEl) return;

    renderPkgButtons();

    panelEl.querySelectorAll("[data-os]").forEach((btn) => {
      btn.setAttribute("aria-pressed", String(btn.dataset.os === state.os));
    });
    panelEl.querySelectorAll("[data-arch]").forEach((btn) => {
      btn.setAttribute("aria-pressed", String(btn.dataset.arch === state.arch));
    });

    if (pkgRow) {
      pkgRow.hidden = false;
    }

    let asset = resolveAsset(state.os, state.arch, state.pkg);
    let activePkg = state.pkg;
    if (releaseAssets.length && !asset && state.pkg !== "binary") {
      const fallbackBinary = resolveAsset(state.os, state.arch, "binary");
      if (fallbackBinary) {
        asset = fallbackBinary;
        activePkg = "binary";
      }
    }

    const filename = asset?.name || expectedFilename(state.os, state.arch, activePkg);
    const url = asset?.browser_download_url || `${fallbackReleaseUrl}/download/${filename}`;
    heroBtn.setAttribute("href", releaseAssets.length && !asset ? fallbackReleaseUrl : url);

    if (userOverrode || state.detected) {
      const osLabel = state.os === "linux" && state.distro ? state.distro : osLabels[state.os];
      heroBtn.textContent = `Download for ${osLabel} (${archLabels[state.arch]} ${pkgLabels[activePkg]})`;
    } else {
      heroBtn.textContent = "Download";
    }

    if (assetNameEl) {
      assetNameEl.textContent = filename;
    }
  }

  function positionPopoverFallback() {
    if (!panelEl || !splitEl || CSS.supports("position-area: block-end")) return;
    if (!panelEl.matches(":popover-open")) return;
    const anchor = splitEl.getBoundingClientRect();
    const panel = panelEl.getBoundingClientRect();
    const pad = 16;
    const gap = 8;
    let top = anchor.bottom + gap;
    if (top + panel.height > window.innerHeight - pad && anchor.top - gap - panel.height >= pad) {
      top = anchor.top - gap - panel.height;
    }
    const left = Math.max(pad, Math.min(anchor.left, window.innerWidth - panel.width - pad));
    panelEl.style.top = `${Math.round(top)}px`;
    panelEl.style.left = `${Math.round(left)}px`;
  }

  panelEl?.addEventListener("click", (e) => {
    const btn = e.target.closest("button");
    if (!btn) return;
    if (btn.dataset.os) {
      state.os = btn.dataset.os;
      if (state.os !== "linux") state.distro = "";
      state.pkg = defaultPkgFor(state.os, state.distro);
      state.detected = true;
      userOverrode = true;
      renderDownload();
      positionPopoverFallback();
    } else if (btn.dataset.arch) {
      state.arch = btn.dataset.arch;
      state.detected = true;
      userOverrode = true;
      renderDownload();
    } else if (btn.dataset.pkg) {
      state.pkg = btn.dataset.pkg;
      state.detected = true;
      userOverrode = true;
      renderDownload();
    }
  });

  panelEl?.addEventListener("toggle", (e) => {
    const open = e.newState === "open";
    triggerBtn?.setAttribute("aria-expanded", String(open));
    if (open) positionPopoverFallback();
  });

  window.addEventListener("resize", positionPopoverFallback);

  heroBtn?.addEventListener("click", () => {
    if (panelEl?.matches(":popover-open")) panelEl.hidePopover();
  });

  renderDownload();

  if (navigator.userAgentData?.getHighEntropyValues) {
    navigator.userAgentData
      .getHighEntropyValues(["architecture", "platform"])
      .then((ua) => {
        if (userOverrode) return;
        const p = (ua.platform || "").toLowerCase();
        if (p.includes("win")) {
          state.os = "windows";
          state.detected = true;
        } else if (p.includes("mac")) {
          state.os = "macos";
          state.detected = true;
        } else if (p.includes("linux")) {
          state.os = "linux";
          state.detected = true;
          state.distro = detectDistro(navigator.userAgent || "");
        }
        if ((ua.architecture || "").toLowerCase().includes("arm")) {
          state.arch = "arm64";
        } else if ((ua.architecture || "").toLowerCase().includes("x86")) {
          state.arch = "amd64";
        }
        renderDownload();
      })
      .catch(() => {});
  }

  fetch(apiUrl, { headers: { Accept: "application/vnd.github+json" } })
    .then((res) => (res.ok ? res.json() : null))
    .then((data) => {
      if (Array.isArray(data?.assets)) {
        releaseAssets = data.assets;
        renderDownload();
      }
    })
    .catch(() => {});

  const timers = new WeakMap();
  async function writeClipboard(text) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      try {
        await navigator.clipboard.writeText(text);
        return true;
      } catch {}
    }
    const ta = Object.assign(document.createElement("textarea"), { value: text });
    ta.setAttribute("readonly", "");
    ta.style.cssText = "position:fixed;inset-block-start:0;opacity:0";
    document.body.append(ta);
    ta.select();
    try {
      return document.execCommand("copy");
    } finally {
      ta.remove();
    }
  }

  function flashButton(btn, labelEl, ok, resetText) {
    clearTimeout(timers.get(btn));
    btn.setAttribute("data-copied", ok ? "true" : "");
    if (labelEl) labelEl.textContent = ok ? "Copied" : "Failed";
    timers.set(
      btn,
      setTimeout(() => {
        btn.removeAttribute("data-copied");
        if (labelEl) labelEl.textContent = resetText;
      }, 1800),
    );
  }

  document.addEventListener("click", async (event) => {
    const btn = event.target.closest("[data-copy-target]");
    if (btn) {
      const el = document.getElementById(btn.getAttribute("data-copy-target"));
      if (!el) return;
      const ok = await writeClipboard(el.innerText.trim());
      flashButton(btn, btn, ok, "Copy");
    }
  });
})();
