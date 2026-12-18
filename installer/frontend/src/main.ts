import { codeFromError, isProgressEvent, loadBridge } from "./backend";
import type { Bridge, DetectResult, InstallResult, ProgressEvent } from "./backend";
import { messageFor, uninstallMessageFor } from "./messages";

type Screen =
  | { kind: "detecting" }
  | { kind: "start"; detect: DetectResult }
  | { kind: "installing" }
  | { kind: "done"; result: InstallResult }
  | { kind: "error"; code: string };

type Child = Node | string | null | false;

interface ElementProps {
  class?: string;
  attrs?: Record<string, string>;
}

interface Action {
  label: string;
  run: () => void;
  busy?: boolean;
  disabled?: boolean;
}

interface ProgressView {
  fill: HTMLElement;
  track: HTMLElement;
  count: HTMLElement;
  percent: HTMLElement;
  file: HTMLElement;
}

const totalSteps = 3;
const toastMs = 5000;
const packDisplayName = "ลูกพี่ก้อง";

function h<K extends keyof HTMLElementTagNameMap>(tag: K, props: ElementProps = {}, ...children: Child[]): HTMLElementTagNameMap[K] {
  const el = document.createElement(tag);
  if (props.class) {
    el.className = props.class;
  }
  if (props.attrs) {
    for (const [key, value] of Object.entries(props.attrs)) {
      el.setAttribute(key, value);
    }
  }
  for (const child of children) {
    if (child === null || child === false) {
      continue;
    }
    el.append(child);
  }
  return el;
}

function requireElement<T extends HTMLElement>(root: ParentNode, selector: string, type: new () => T): T {
  const el = root.querySelector(selector);
  if (!(el instanceof type)) {
    throw new Error(`missing element ${selector}`);
  }
  return el;
}

function buildButton(variant: string, id: string): HTMLButtonElement {
  return h("button", { class: `btn ${variant}`, attrs: { type: "button", id } },
    h("span", { class: "btn-spinner", attrs: { "aria-hidden": "true" } }),
    h("span", { class: "btn-label" }),
  );
}

function setButton(button: HTMLButtonElement, action: Action | null): void {
  const label = requireElement(button, ".btn-label", HTMLSpanElement);
  if (action === null) {
    button.classList.add("is-hidden");
    button.disabled = true;
    button.setAttribute("aria-hidden", "true");
    button.tabIndex = -1;
    return;
  }
  button.classList.remove("is-hidden");
  button.removeAttribute("aria-hidden");
  button.tabIndex = 0;
  label.textContent = action.label;
  button.disabled = action.busy === true || action.disabled === true;
  button.classList.toggle("is-busy", action.busy === true);
  button.setAttribute("aria-busy", action.busy === true ? "true" : "false");
}

function launcherNames(official: boolean, tlauncher: boolean): string {
  if (official && tlauncher) {
    return "Minecraft Launcher, TLauncher";
  }
  if (official) {
    return "Minecraft Launcher";
  }
  if (tlauncher) {
    return "TLauncher";
  }
  return "";
}

function folderProblem(code: string): boolean {
  return code === "no-minecraft" || code === "no-launcher";
}

function stepOf(screen: Screen): number {
  switch (screen.kind) {
    case "detecting":
    case "start":
      return 1;
    case "installing":
    case "error":
      return 2;
    case "done":
      return 3;
  }
}

async function boot(): Promise<void> {
  const root = document.getElementById("app");
  if (!root) {
    return;
  }
  const loaded = await loadBridge();
  const bridge: Bridge = loaded.bridge;

  const stepLabel = h("p", { class: "step-label" });
  const stepBar = h("ol", { class: "step-bar", attrs: { "aria-hidden": "true" } },
    h("li"), h("li"), h("li"),
  );
  const content = h("div", { class: "content" });
  const secondary = buildButton("btn-secondary", "secondary");
  const primary = buildButton("btn-primary", "primary");
  const versionText = h("span", { class: "foot-version" });
  const uninstallButton = h("button", { class: "link-button is-hidden", attrs: { type: "button", id: "uninstall", "aria-hidden": "true", tabindex: "-1" } }, "ถอนการติดตั้ง");
  const toastRegion = h("div", { class: "toast-region", attrs: { role: "status", "aria-live": "polite" } });

  root.append(
    h("main", { class: "shell" },
      h("header", { class: "head" },
        h("div", { class: "brand" },
          h("h1", { class: "brand-title" }, packDisplayName),
          h("p", { class: "brand-sub" }, "ตัวติดตั้งสำหรับเข้าเซิร์ฟ"),
        ),
        h("div", { class: "steps" }, stepLabel, stepBar),
      ),
      h("section", { class: "panel" },
        content,
        h("div", { class: "actions" }, secondary, primary),
      ),
      h("footer", { class: "foot" }, versionText, uninstallButton),
    ),
    toastRegion,
  );

  let screen: Screen = { kind: "detecting" };
  let primaryAction: Action | null = null;
  let secondaryAction: Action | null = null;
  let progressView: ProgressView | null = null;
  let installing = false;
  let picking = false;
  let toastTimer = 0;

  primary.addEventListener("click", () => {
    if (!primary.disabled && primaryAction) {
      primaryAction.run();
    }
  });
  secondary.addEventListener("click", () => {
    if (!secondary.disabled && secondaryAction) {
      secondaryAction.run();
    }
  });

  const setActions = (next: { primary: Action | null; secondary: Action | null }): void => {
    primaryAction = next.primary;
    secondaryAction = next.secondary;
    setButton(primary, primaryAction);
    setButton(secondary, secondaryAction);
  };

  const setUninstallVisible = (visible: boolean): void => {
    uninstallButton.classList.toggle("is-hidden", !visible);
    uninstallButton.disabled = !visible;
    uninstallButton.tabIndex = visible ? 0 : -1;
    if (visible) {
      uninstallButton.removeAttribute("aria-hidden");
    } else {
      uninstallButton.setAttribute("aria-hidden", "true");
    }
  };

  const showToast = (text: string, tone: "success" | "error"): void => {
    window.clearTimeout(toastTimer);
    toastRegion.replaceChildren(h("div", { class: `toast toast-${tone}` }, text));
    toastTimer = window.setTimeout(() => {
      toastRegion.replaceChildren();
    }, toastMs);
  };

  const field = (label: string, ...value: Child[]): HTMLElement =>
    h("div", { class: "field" }, h("p", { class: "field-label" }, label), ...value);

  const renderDetecting = (): Node[] => [
    h("div", { class: "skeleton-field" }, h("span", { class: "skeleton skeleton-label" }), h("span", { class: "skeleton skeleton-line" }), h("span", { class: "skeleton skeleton-line short" })),
    h("hr", { class: "divider" }),
    h("div", { class: "skeleton-field" }, h("span", { class: "skeleton skeleton-label" }), h("span", { class: "skeleton skeleton-line short" })),
    h("p", { class: "visually-hidden" }, "กำลังหา Minecraft ในเครื่อง"),
  ];

  const renderStart = (detect: DetectResult): Node[] => {
    if (detect.minecraftDir === "") {
      return [
        h("h2", { class: "screen-title" }, "ยังไม่เจอ Minecraft ในเครื่อง"),
        h("p", { class: "body-text" }, "เปิด launcher แล้วเข้าเล่นสักครั้งก่อน จากนั้นกดตรวจหาอีกครั้ง"),
        h("p", { class: "body-text" }, "ถ้าติดตั้ง Minecraft ไว้ที่อื่น กดเลือกโฟลเดอร์เอง แล้วเลือกโฟลเดอร์ .minecraft"),
      ];
    }
    const names = launcherNames(detect.official, detect.tlauncher);
    if (names === "") {
      const pick = h("button", { class: "link-button", attrs: { type: "button", id: "choose-dir-link" } }, "เลือกโฟลเดอร์ .minecraft เอง");
      pick.addEventListener("click", () => void chooseDir(pick));
      return [
        field("เจอ Minecraft ที่", h("p", { class: "path", attrs: { id: "minecraft-dir" } }, detect.minecraftDir)),
        h("hr", { class: "divider" }),
        field("launcher ที่พบ",
          h("div", { class: "note note-warning", attrs: { id: "no-launcher" } },
            h("p", {}, messageFor("no-launcher")),
            pick,
          ),
        ),
      ];
    }
    const nodes: Node[] = [
      field("เจอ Minecraft ที่", h("p", { class: "path", attrs: { id: "minecraft-dir" } }, detect.minecraftDir)),
      h("hr", { class: "divider" }),
      field("launcher ที่พบ", h("p", { class: "field-value" }, names)),
      h("hr", { class: "divider" }),
    ];
    if (detect.installed) {
      nodes.push(field("สถานะ", h("p", { class: "field-value" }, `ติดตั้งแพ็กรุ่น ${detect.packVersion} ไว้แล้ว กดปุ่มด้านล่างเพื่ออัปเดตเป็นรุ่นล่าสุด`)));
    } else {
      nodes.push(h("p", { class: "hint" }, `ตัวติดตั้งจะโหลด mod ของแพ็กและสร้างโปรไฟล์ "${packDisplayName}" ให้ ไม่แตะ mod หรือโลกเดิมของคุณ`));
    }
    return nodes;
  };

  const renderInstalling = (): Node[] => {
    const fill = h("div", { class: "progress-fill" });
    const track = h("div", { class: "progress-track", attrs: { role: "progressbar", "aria-label": "ความคืบหน้าการติดตั้ง", "aria-valuemin": "0", "aria-valuemax": "100", "aria-valuenow": "0" } }, fill);
    const count = h("span", { class: "progress-count" }, "กำลังอ่านรายการไฟล์");
    const percent = h("span", { class: "progress-percent" }, "0%");
    const file = h("p", { class: "file-slot", attrs: { id: "current-file" } }, "กำลังโหลดรายการ mod จากเซิร์ฟ");
    progressView = { fill, track, count, percent, file };
    return [
      h("h2", { class: "screen-title" }, "กำลังติดตั้ง"),
      h("p", { class: "body-text" }, "อย่าปิดหน้าต่างนี้จนกว่าจะเสร็จ ใช้เวลาไม่กี่นาทีขึ้นกับความเร็วเน็ต"),
      track,
      h("div", { class: "progress-meta", attrs: { role: "status", "aria-live": "polite" } }, count, percent),
      field("ไฟล์ที่กำลังทำ", file),
    ];
  };

  const renderDone = (result: InstallResult): Node[] => {
    const launcherStep = result.official && result.tlauncher
      ? "เปิด Minecraft Launcher หรือ TLauncher"
      : result.tlauncher ? "เปิด TLauncher" : "เปิด Minecraft Launcher";
    const pickStep = result.official && result.tlauncher
      ? `เลือกโปรไฟล์ "${packDisplayName}" (ใน TLauncher เลือกเวอร์ชัน lukpeekong-1.21.1) แล้วกดเล่น`
      : result.tlauncher ? "เลือกเวอร์ชัน lukpeekong-1.21.1 แล้วกดเล่น" : `เลือกโปรไฟล์ "${packDisplayName}" แล้วกดเล่น`;
    const nodes: Node[] = [
      h("h2", { class: "screen-title" }, `ติดตั้งแพ็กรุ่น ${result.packVersion} เสร็จแล้ว`),
      h("p", { class: "field-label" }, "วิธีเล่น"),
      h("ol", { class: "how-to" },
        h("li", {}, launcherStep),
        h("li", {}, pickStep),
        h("li", {}, `ในเกมกด Multiplayer แล้วเลือกเซิร์ฟ "${packDisplayName}"`),
      ),
      h("p", { class: "note" }, "ส่งชื่อในเกมของคุณให้เจ้าของเซิร์ฟ เพื่อเพิ่มเข้า whitelist ก่อนเข้าเล่น ชื่อต้องตรงทั้งตัวพิมพ์เล็กและใหญ่"),
    ];
    if (result.tlauncher) {
      nodes.push(h("p", { class: "note note-warning" }, "ใน TLauncher ตั้ง RAM อย่างน้อย 4 GB ในหน้าตั้งค่า ไม่อย่างนั้นเกมอาจค้างหรือปิดเอง"));
    }
    if (result.installerOutdated) {
      const url = result.installerUrl;
      const link = h("button", { class: "link-button", attrs: { type: "button", id: "download-new" } }, "โหลดตัวติดตั้งรุ่นใหม่");
      link.addEventListener("click", () => {
        if (url.startsWith("https://")) {
          bridge.runtime.BrowserOpenURL(url);
        }
      });
      nodes.push(h("div", { class: "note note-warning" },
        h("p", {}, "มีตัวติดตั้งรุ่นใหม่แล้ว ใช้รุ่นใหม่ในการอัปเดตครั้งหน้า"),
        link,
      ));
    }
    return nodes;
  };

  const renderError = (code: string): Node[] => {
    const nodes: Node[] = [
      h("h2", { class: "screen-title" }, "ติดตั้งไม่สำเร็จ"),
      h("p", { class: "error-text", attrs: { id: "error-message", role: "alert" } }, messageFor(code)),
    ];
    if (!folderProblem(code) && !messageFor(code).includes("log")) {
      nodes.push(h("p", { class: "hint" }, "ถ้าลองแล้วยังไม่ได้ กดเปิดโฟลเดอร์ log แล้วส่งไฟล์ installer.log ให้เจ้าของเซิร์ฟ"));
    }
    return nodes;
  };

  const show = (next: Screen): void => {
    screen = next;
    progressView = null;
    const step = stepOf(next);
    stepLabel.textContent = `ขั้นตอน ${step} จาก ${totalSteps}`;
    Array.from(stepBar.children).forEach((item, index) => {
      item.classList.toggle("is-done", index < step);
    });
    let nodes: Node[];
    switch (next.kind) {
      case "detecting":
        nodes = renderDetecting();
        setActions({ primary: { label: "ติดตั้งและเตรียมเข้าเซิร์ฟ", run: () => undefined, disabled: true }, secondary: null });
        break;
      case "start":
        nodes = renderStart(next.detect);
        if (next.detect.minecraftDir === "") {
          setActions({
            primary: { label: "เลือกโฟลเดอร์เอง", run: () => void chooseDir(primary) },
            secondary: { label: "ตรวจอีกครั้ง", run: () => void detect() },
          });
        } else if (!next.detect.official && !next.detect.tlauncher) {
          setActions({
            primary: { label: "ติดตั้งและเตรียมเข้าเซิร์ฟ", run: () => undefined, disabled: true },
            secondary: { label: "ตรวจอีกครั้ง", run: () => void detect() },
          });
        } else {
          setActions({
            primary: { label: "ติดตั้งและเตรียมเข้าเซิร์ฟ", run: () => void startInstall() },
            secondary: { label: "เปลี่ยนโฟลเดอร์", run: () => void chooseDir(secondary) },
          });
        }
        break;
      case "installing":
        nodes = renderInstalling();
        setActions({ primary: { label: "กำลังติดตั้ง", run: () => undefined, busy: true }, secondary: null });
        break;
      case "done":
        nodes = renderDone(next.result);
        setActions({ primary: { label: "ปิดตัวติดตั้ง", run: () => bridge.runtime.Quit() }, secondary: null });
        break;
      case "error":
        nodes = renderError(next.code);
        setActions(folderProblem(next.code)
          ? {
            primary: { label: "ตรวจอีกครั้ง", run: () => void detect() },
            secondary: { label: "เลือกโฟลเดอร์เอง", run: () => void chooseDir(secondary) },
          }
          : {
            primary: { label: "ลองอีกครั้ง", run: () => void startInstall() },
            secondary: { label: "เปิดโฟลเดอร์ log", run: () => void openLog() },
          });
        break;
    }
    setUninstallVisible(next.kind === "start" && next.detect.installed);
    content.replaceChildren(h("div", { class: "screen" }, ...nodes));
    content.scrollTop = 0;
  };

  const updateProgress = (event: ProgressEvent): void => {
    if (screen.kind !== "installing" || progressView === null) {
      return;
    }
    const fraction = event.total > 0 ? Math.min(1, Math.max(0, event.done / event.total)) : 0;
    const pct = Math.floor(fraction * 100);
    progressView.fill.style.transform = `scaleX(${fraction})`;
    progressView.track.setAttribute("aria-valuenow", String(pct));
    progressView.count.textContent = `${event.done} จาก ${event.total} ไฟล์`;
    progressView.percent.textContent = `${pct}%`;
    progressView.file.textContent = event.current === "" ? "กำลังตรวจไฟล์" : event.current;
    progressView.file.title = event.current;
  };

  const detect = async (): Promise<void> => {
    show({ kind: "detecting" });
    let result: DetectResult;
    try {
      result = await bridge.app.Detect();
    } catch {
      result = { minecraftDir: "", official: false, tlauncher: false, installed: false, packVersion: 0 };
    }
    show({ kind: "start", detect: result });
  };

  const startInstall = async (): Promise<void> => {
    if (installing) {
      return;
    }
    installing = true;
    show({ kind: "installing" });
    try {
      const result = await bridge.app.Install();
      show({ kind: "done", result });
    } catch (error) {
      show({ kind: "error", code: codeFromError(error) });
    } finally {
      installing = false;
    }
  };

  const chooseDir = async (button: HTMLButtonElement): Promise<void> => {
    if (picking) {
      return;
    }
    picking = true;
    primary.disabled = true;
    secondary.disabled = true;
    button.classList.add("is-busy");
    button.setAttribute("aria-busy", "true");
    try {
      const chosen = await bridge.app.ChooseDir();
      if (chosen !== "") {
        await detect();
        return;
      }
    } catch (error) {
      showToast(messageFor(codeFromError(error)), "error");
    } finally {
      picking = false;
      button.classList.remove("is-busy");
      button.setAttribute("aria-busy", "false");
    }
    setButton(primary, primaryAction);
    setButton(secondary, secondaryAction);
  };

  const openLog = async (): Promise<void> => {
    try {
      await bridge.app.OpenLogFolder();
    } catch (error) {
      const code = codeFromError(error);
      showToast(code === "no-minecraft" ? "ยังไม่มีไฟล์ log เพราะยังไม่เจอโฟลเดอร์ Minecraft กดเลือกโฟลเดอร์เองก่อน" : messageFor(code), "error");
    }
  };

  const openUninstallModal = (): void => {
    const lastFocus = document.activeElement;
    const errorText = h("p", { attrs: { id: "uninstall-error", role: "alert" } });
    const logLink = h("button", { class: "link-button is-hidden", attrs: { type: "button", id: "uninstall-log", "aria-hidden": "true", tabindex: "-1" } }, "เปิดโฟลเดอร์ log");
    logLink.addEventListener("click", () => void openLog());
    const errorSlot = h("div", { class: "modal-error", attrs: { id: "uninstall-error-area" } }, errorText, logLink);
    const setLogLink = (visible: boolean): void => {
      logLink.classList.toggle("is-hidden", !visible);
      logLink.tabIndex = visible ? 0 : -1;
      if (visible) {
        logLink.removeAttribute("aria-hidden");
      } else {
        logLink.setAttribute("aria-hidden", "true");
      }
    };
    const cancel = h("button", { class: "btn btn-secondary", attrs: { type: "button", id: "uninstall-cancel" } }, h("span", { class: "btn-label" }, "ยกเลิก"));
    const confirm = buildButton("btn-danger", "uninstall-confirm");
    setButton(confirm, { label: "ลบลูกพี่ก้องออกจากเครื่อง", run: () => undefined });
    const dialog = h("div", { class: "modal", attrs: { role: "dialog", "aria-modal": "true", "aria-labelledby": "uninstall-title", "aria-describedby": "uninstall-desc" } },
      h("h2", { class: "screen-title", attrs: { id: "uninstall-title" } }, "ลบลูกพี่ก้องออกจากเครื่อง"),
      h("p", { class: "body-text", attrs: { id: "uninstall-desc" } }, "สิ่งที่จะถูกลบ กู้คืนไม่ได้:"),
      h("ul", { class: "loss-list" },
        h("li", {}, `โปรไฟล์ "${packDisplayName}" ใน launcher`),
        h("li", {}, "เวอร์ชัน lukpeekong-1.21.1"),
        h("li", {}, "โฟลเดอร์ lukpeekong ทั้งโฟลเดอร์ รวมโลก singleplayer (saves) และรูปหน้าจอ (screenshots) ที่อยู่ในนั้น"),
        h("li", {}, `รายการเซิร์ฟ "${packDisplayName}" ในรายการเซิร์ฟของ TLauncher`),
      ),
      h("p", { class: "hint" }, "mod ในโฟลเดอร์ mods ของคุณเองจะไม่ถูกแตะ"),
      errorSlot,
      h("div", { class: "modal-actions" }, cancel, confirm),
    );
    const overlay = h("div", { class: "overlay" }, dialog);
    let busy = false;

    const close = (): void => {
      if (busy) {
        return;
      }
      document.removeEventListener("keydown", onKey);
      overlay.remove();
      if (lastFocus instanceof HTMLElement && lastFocus.isConnected && !lastFocus.classList.contains("is-hidden")) {
        lastFocus.focus();
      } else {
        primary.focus();
      }
    };

    const onKey = (event: KeyboardEvent): void => {
      if (event.key === "Escape") {
        event.preventDefault();
        close();
        return;
      }
      if (event.key !== "Tab") {
        return;
      }
      const focusable = [logLink, cancel, confirm].filter((el) => !el.disabled && !el.classList.contains("is-hidden"));
      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      if (!first || !last) {
        event.preventDefault();
        return;
      }
      if (event.shiftKey && document.activeElement === first) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault();
        first.focus();
      }
    };

    cancel.addEventListener("click", close);
    overlay.addEventListener("click", (event) => {
      if (event.target === overlay) {
        close();
      }
    });
    confirm.addEventListener("click", () => {
      if (busy) {
        return;
      }
      busy = true;
      cancel.disabled = true;
      setButton(confirm, { label: "ลบลูกพี่ก้องออกจากเครื่อง", run: () => undefined, busy: true });
      errorText.textContent = "";
      setLogLink(false);
      void bridge.app.Uninstall().then(
        () => {
          busy = false;
          close();
          showToast("ลบลูกพี่ก้องออกจากเครื่องแล้ว", "success");
          void detect();
        },
        (error: unknown) => {
          busy = false;
          cancel.disabled = false;
          setButton(confirm, { label: "ลบลูกพี่ก้องออกจากเครื่อง", run: () => undefined });
          const message = uninstallMessageFor(codeFromError(error));
          errorText.textContent = message.text;
          setLogLink(message.logLink);
          confirm.focus();
        },
      );
    });
    document.addEventListener("keydown", onKey);
    document.body.append(overlay);
    cancel.focus();
  };

  uninstallButton.addEventListener("click", () => {
    if (screen.kind === "start" && screen.detect.installed) {
      openUninstallModal();
    }
  });

  bridge.runtime.EventsOn("progress", (...data: unknown[]) => {
    const event = data[0];
    if (isProgressEvent(event)) {
      updateProgress(event);
    }
  });

  if (!loaded.available) {
    show({ kind: "error", code: "unknown" });
    return;
  }
  try {
    versionText.textContent = `ตัวติดตั้งรุ่น ${await bridge.app.Version()}`;
  } catch {
    versionText.textContent = "";
  }
  await detect();
}

void boot();
