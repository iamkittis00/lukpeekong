import type { Bridge, DetectResult, InstallResult, ProgressEvent } from "./backend";

const mockFiles = [
  "fabric-api-0.116.7+1.21.1.jar",
  "farmersdelight-1.21.1-3.2.2+refabricated.jar",
  "fresh-animations-v2.3.zip",
  "FA+Player-Extension-1.21.1.zip",
  "voicechat-fabric-1.21.1-2.5.36.jar",
  "sodium-fabric-0.6.13+mc1.21.1.jar",
  "seasons-delight-extremely-long-file-name-for-ellipsis-check-1.21.1.jar",
];

function wait(ms: number): Promise<void> {
  return new Promise((resolve) => window.setTimeout(resolve, ms));
}

function codeError(code: string): Error {
  return new Error(JSON.stringify({ code }));
}

export function createMockBridge(params: URLSearchParams): Bridge {
  const scene = params.get("mock") ?? "found";
  const outcome = params.get("result") ?? "ok";
  const uninstallOutcome = params.get("uninstall") ?? "ok";
  const total = Number(params.get("files") ?? "40");
  const stepMs = Number(params.get("step") ?? "90");
  const listeners = new Set<(...data: unknown[]) => void>();
  let dir = scene === "notfound" ? "" : "C:\\Users\\สมชาย ใจดี\\AppData\\Roaming\\.minecraft";
  let installed = scene === "installed";

  const emit = (event: ProgressEvent): void => {
    listeners.forEach((listener) => listener(event));
  };

  return {
    app: {
      async Detect(): Promise<DetectResult> {
        await wait(Number(params.get("detect") ?? "400"));
        return {
          minecraftDir: dir,
          official: dir !== "" && scene !== "tlauncher" && scene !== "nolauncher",
          tlauncher: dir !== "" && (scene === "tlauncher" || scene === "installed"),
          installed: dir !== "" && installed,
          packVersion: installed ? 3 : 0,
        };
      },
      async ChooseDir(): Promise<string> {
        await wait(300);
        if (params.get("choose") === "cancel") {
          return "";
        }
        dir = "D:\\Games\\.minecraft";
        return dir;
      },
      async Install(): Promise<InstallResult> {
        await wait(600);
        const failAt = outcome === "ok" || outcome === "outdated" ? -1 : Math.floor(total / 2);
        for (let done = 1; done <= total; done += 1) {
          await wait(stepMs);
          if (done === failAt) {
            throw codeError(outcome);
          }
          emit({ done, total, current: mockFiles[done % mockFiles.length] ?? "" });
        }
        await wait(300);
        installed = true;
        return {
          packVersion: 3,
          official: scene !== "tlauncher",
          tlauncher: scene === "tlauncher" || scene === "installed",
          installerOutdated: outcome === "outdated",
          installerUrl: "https://github.com/iamkittis00/lukpeekong/releases/latest/download/LukPeeKong-Setup.exe",
        };
      },
      async Uninstall(): Promise<void> {
        await wait(1200);
        if (uninstallOutcome !== "ok") {
          throw codeError(uninstallOutcome);
        }
        installed = false;
      },
      async OpenLogFolder(): Promise<void> {
        await wait(100);
        if (params.get("log") === "missing") {
          throw codeError("no-minecraft");
        }
      },
      async Version(): Promise<string> {
        return "1.0.0";
      },
    },
    runtime: {
      EventsOn(name: string, callback: (...data: unknown[]) => void): () => void {
        if (name !== "progress") {
          return () => undefined;
        }
        listeners.add(callback);
        return () => {
          listeners.delete(callback);
        };
      },
      BrowserOpenURL(url: string): void {
        document.title = `open ${url}`;
      },
      Quit(): void {
        document.title = "quit";
      },
    },
  };
}
