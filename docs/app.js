(() => {
  const repo = "PXR05/fto";
  const apiUrl = `https://api.github.com/repos/${repo}/releases/latest`;
  const fallbackReleaseUrl = `https://github.com/${repo}/releases/latest`;
  // TODO: replace with live Google Play Store URL once published
  const playStoreUrl = "https://play.google.com/store/apps/details?id=dev.pxr0.fto";

  const splitEl = document.getElementById("dl-split");
  const heroBtn = document.getElementById("hero-dl-btn");
  const triggerBtn = document.getElementById("dl-picker-trigger");
  const panelEl = document.getElementById("dl-picker-panel");
  const archRow = document.getElementById("dl-arch-row");
  const archGroup = document.getElementById("dl-arch-group");
  const pkgRow = document.getElementById("dl-pkg-row");
  const pkgGroup = document.getElementById("dl-pkg-group");
  const assetNameEl = document.getElementById("dl-asset-name");

  const osLabels = { windows: "Windows", macos: "macOS", linux: "Linux", android: "Android" };
  const archLabels = {
    amd64: "x64",
    arm64: "ARM64",
    "arm64-v8a": "ARM64",
    "armeabi-v7a": "ARMv7",
    x86_64: "x86_64",
    universal: "Universal",
  };
  const desktopArchOptions = [
    { id: "amd64", label: "x64" },
    { id: "arm64", label: "ARM64" },
  ];
  const androidArchOptions = [
    { id: "arm64-v8a", label: "ARM64" },
    { id: "armeabi-v7a", label: "ARMv7" },
    { id: "x86_64", label: "x86_64" },
    { id: "universal", label: "Universal" },
  ];
  const pkgLabels = {
    installer: "installer",
    binary: "CLI binary",
    ui: "UI binary",
    deb: ".deb",
    rpm: ".rpm",
    appimage: "AppImage",
    // play: "Google Play",
    apk: "APK",
  };
  const pkgOptionsByOS = {
    windows: [
      { id: "installer", label: "Installer" },
      { id: "ui", label: "UI" },
      { id: "binary", label: "CLI" },
    ],
    macos: [
      { id: "installer", label: "Installer" },
      { id: "ui", label: "UI" },
      { id: "binary", label: "CLI" },
    ],
    linux: [
      { id: "deb", label: ".deb" },
      { id: "rpm", label: ".rpm" },
      { id: "appimage", label: "AppImage" },
      { id: "ui", label: "UI" },
      { id: "binary", label: "CLI" },
    ],
    android: [
      // { id: "play", label: "Google Play" },
      { id: "apk", label: "APK" },
    ],
  };

  function defaultPkgFor(os, distro) {
    if (os === "android") return "apk";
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
    const isIOS = /iPhone|iPad|iPod/i.test(ua);

    let os = "windows";
    let detected = false;
    let distro = "";
    if (/Android/i.test(ua)) {
      os = "android";
      detected = true;
    } else if (!isIOS) {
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
    let arch = isArm ? "arm64" : "amd64";
    if (os === "android") {
      if (/x86_64|amd64/i.test(ua)) arch = "x86_64";
      else if (/armeabi-v7a|armv7/i.test(ua) && !isArm) arch = "armeabi-v7a";
      else arch = "arm64-v8a";
    }
    return { os, arch, pkg: defaultPkgFor(os, distro), distro, detected };
  }

  const state = detectPlatform();
  let userOverrode = false;
  let releaseAssets = [];

  function expectedFilename(os, arch, pkg) {
    if (os === "android") return `fto-android-${arch || "arm64-v8a"}.apk`;
    if (os === "windows") {
      if (pkg === "installer") return `fto-windows-${arch}-setup.exe`;
      if (pkg === "ui") return `fto-ui-windows-${arch}.exe`;
      return `fto-windows-${arch}.exe`;
    }
    if (os === "macos") {
      if (pkg === "installer") return `fto-darwin-${arch}.pkg`;
      if (pkg === "ui") return `fto-ui-darwin-${arch}`;
      return `fto-darwin-${arch}`;
    }
    if (pkg === "deb") return `fto-linux-${arch}.deb`;
    if (pkg === "rpm") return `fto-linux-${arch}.rpm`;
    if (pkg === "appimage") return `fto-linux-${arch}.AppImage`;
    if (pkg === "ui") return `fto-ui-linux-${arch}`;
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

  function renderArchButtons() {
    if (!archGroup) return;
    const options = state.os === "android" ? androidArchOptions : desktopArchOptions;
    if (!options.some((o) => o.id === state.arch)) {
      state.arch = state.os === "android" ? "arm64-v8a" : "amd64";
    }
    archGroup.innerHTML = "";
    for (const opt of options) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "seg-btn";
      btn.dataset.arch = opt.id;
      btn.setAttribute("aria-pressed", String(opt.id === state.arch));
      btn.textContent = opt.label;
      archGroup.appendChild(btn);
    }
  }

  function renderDownload() {
    if (!heroBtn || !panelEl) return;

    renderArchButtons();
    renderPkgButtons();

    panelEl.querySelectorAll("[data-os]").forEach((btn) => {
      btn.setAttribute("aria-pressed", String(btn.dataset.os === state.os));
    });

    const isAndroid = state.os === "android";
    const isPlayStore = isAndroid && state.pkg === "play";
    if (archRow) archRow.hidden = isPlayStore;
    if (pkgRow) pkgRow.hidden = false;

    if (isPlayStore) {
      heroBtn.setAttribute("href", playStoreUrl);
      heroBtn.setAttribute("target", "_blank");
      heroBtn.setAttribute("rel", "noopener noreferrer");
      heroBtn.textContent = (userOverrode || state.detected)
        ? "Download for Android (Google Play)"
        : "Download";
      if (assetNameEl) {
        assetNameEl.textContent = "Google Play Store";
      }
      return;
    }

    heroBtn.removeAttribute("target");
    heroBtn.removeAttribute("rel");

    let asset = resolveAsset(state.os, state.arch, state.pkg);
    let activePkg = state.pkg;
    let activeArch = state.arch;
    if (isAndroid && !userOverrode && releaseAssets.length && !asset && state.arch !== "universal") {
      const fallbackUniversal = resolveAsset("android", "universal", "apk");
      if (fallbackUniversal) {
        asset = fallbackUniversal;
        activeArch = "universal";
      }
    }
    if (!isAndroid && !userOverrode && releaseAssets.length && !asset && state.pkg !== "binary" && state.pkg !== "ui") {
      const fallbackBinary = resolveAsset(state.os, state.arch, "binary");
      if (fallbackBinary) {
        asset = fallbackBinary;
        activePkg = "binary";
      }
    }

    const filename = asset?.name || expectedFilename(state.os, activeArch, activePkg);
    const url = asset?.browser_download_url || `${fallbackReleaseUrl}/download/${filename}`;
    heroBtn.setAttribute("href", releaseAssets.length && !asset ? fallbackReleaseUrl : url);

    if (userOverrode || state.detected) {
      if (isAndroid) {
        heroBtn.textContent = `Download for Android (${archLabels[activeArch] || activeArch} APK)`;
      } else {
        const osLabel = state.os === "linux" && state.distro ? state.distro : osLabels[state.os];
        heroBtn.textContent = `Download for ${osLabel} (${archLabels[activeArch]} ${pkgLabels[activePkg]})`;
      }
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
        if (p.includes("android")) {
          state.os = "android";
          state.pkg = "apk";
          state.detected = true;
        } else if (p.includes("win")) {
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
          state.arch = state.os === "android" ? "arm64-v8a" : "arm64";
        } else if ((ua.architecture || "").toLowerCase().includes("x86")) {
          state.arch = state.os === "android" ? "x86_64" : "amd64";
        }
        renderDownload();
        if (!userSelectedInterface) {
          setInterfaceTab(isMobileDevice() ? "mobile" : "desktop");
        }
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

  const previewSubEl = document.getElementById("preview-sub");
  const previewSubByTab = {
    desktop: 'Launch FTO from your app menu, or run <code>fto ui</code>.',
    cli: 'Run <code>fto</code> to open the interactive terminal UI.',
    mobile: 'Native Android app with QR scanning, LAN/WAN transfers, and in-app updates.',
  };
  const previewTabs = document.querySelectorAll("[data-interface-tab]");
  const previewPanels = document.querySelectorAll("[data-interface-panel]");
  let userSelectedInterface = false;

  function isMobileDevice() {
    return (
      state.os === "android" ||
      /Android|iPhone|iPad|iPod|Mobile/i.test(navigator.userAgent || "") ||
      navigator.userAgentData?.mobile === true
    );
  }

  function setInterfaceTab(target) {
    previewTabs.forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.interfaceTab === target)));
    previewPanels.forEach((p) => {
      p.hidden = p.dataset.interfacePanel !== target;
    });
    if (previewSubEl && previewSubByTab[target]) {
      previewSubEl.innerHTML = previewSubByTab[target];
    }
  }

  previewTabs.forEach((tab) => {
    tab.addEventListener("click", () => {
      userSelectedInterface = true;
      setInterfaceTab(tab.dataset.interfaceTab);
    });
  });

  setInterfaceTab(isMobileDevice() ? "mobile" : "desktop");

  const lightboxEl = document.getElementById("preview-lightbox");
  const lightboxImg = document.getElementById("lightbox-img");
  const lightboxCaption = document.getElementById("lightbox-caption");
  const lightboxStrip = document.getElementById("lightbox-strip");
  const lightboxClose = document.getElementById("lightbox-close");
  const lightboxPrev = document.getElementById("lightbox-prev");
  const lightboxNext = document.getElementById("lightbox-next");

  let galleryItems = [];
  let galleryIdx = 0;
  let pushedLightboxHistory = false;

  function renderLightbox() {
    if (!galleryItems.length || !lightboxImg) return;
    const item = galleryItems[galleryIdx];
    lightboxImg.src = item.src;
    lightboxImg.alt = item.alt;
    if (lightboxCaption) lightboxCaption.textContent = item.caption;
    if (lightboxStrip) {
      lightboxStrip.querySelectorAll(".lightbox-thumb").forEach((btn, i) => {
        btn.setAttribute("aria-current", i === galleryIdx ? "true" : "false");
      });
    }
  }

  function openLightbox(panel, startIdx) {
    if (!lightboxEl || !panel) return;
    const cards = Array.from(panel.querySelectorAll(".preview-card"));
    galleryItems = cards
      .map((card) => {
        const img = card.querySelector("img");
        const cap = card.querySelector(".preview-caption");
        if (!img) return null;
        return {
          src: img.getAttribute("src") || "",
          alt: img.getAttribute("alt") || "",
          caption: cap ? cap.textContent.trim() : "",
        };
      })
      .filter(Boolean);
    if (!galleryItems.length) return;

    galleryIdx = Math.max(0, Math.min(startIdx, galleryItems.length - 1));
    if (lightboxStrip) {
      lightboxStrip.innerHTML = "";
      galleryItems.forEach((item, i) => {
        const btn = document.createElement("button");
        btn.type = "button";
        btn.className = "lightbox-thumb";
        btn.setAttribute("aria-label", item.caption || `Screenshot ${i + 1}`);
        const thumbImg = document.createElement("img");
        thumbImg.src = item.src;
        thumbImg.alt = "";
        btn.appendChild(thumbImg);
        btn.addEventListener("click", () => {
          galleryIdx = i;
          renderLightbox();
        });
        lightboxStrip.appendChild(btn);
      });
    }
    renderLightbox();
    if (!lightboxEl.open) {
      lightboxEl.showModal();
      history.pushState({ ftoLightbox: true }, "");
      pushedLightboxHistory = true;
    }
  }

  function stepLightbox(delta) {
    if (!galleryItems.length) return;
    galleryIdx = (galleryIdx + delta + galleryItems.length) % galleryItems.length;
    renderLightbox();
  }

  document.querySelectorAll(".preview-grid").forEach((grid) => {
    const frames = Array.from(grid.querySelectorAll(".preview-frame"));
    frames.forEach((frame, idx) => {
      frame.setAttribute("tabindex", "0");
      frame.setAttribute("role", "button");
      const cap = frame.closest(".preview-card")?.querySelector(".preview-caption")?.textContent?.trim();
      frame.setAttribute("aria-label", cap ? `Inspect ${cap}` : "Inspect screenshot");
      frame.addEventListener("click", () => openLightbox(grid, idx));
      frame.addEventListener("keydown", (e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          openLightbox(grid, idx);
        }
      });
    });
  });

  lightboxClose?.addEventListener("click", () => lightboxEl?.close());
  lightboxPrev?.addEventListener("click", () => stepLightbox(-1));
  lightboxNext?.addEventListener("click", () => stepLightbox(1));

  lightboxEl?.addEventListener("click", (e) => {
    if (!e.target.closest(".lightbox-img, .lightbox-nav, .lightbox-thumb, .lightbox-close")) {
      lightboxEl.close();
    }
  });

  lightboxEl?.addEventListener("close", () => {
    if (pushedLightboxHistory) {
      pushedLightboxHistory = false;
      history.back();
    }
  });

  window.addEventListener("popstate", () => {
    if (lightboxEl?.open) {
      pushedLightboxHistory = false;
      lightboxEl.close();
    }
  });

  lightboxEl?.addEventListener("keydown", (e) => {
    if (e.key === "ArrowLeft") {
      e.preventDefault();
      stepLightbox(-1);
    } else if (e.key === "ArrowRight") {
      e.preventDefault();
      stepLightbox(1);
    }
  });
})();
