export interface DetectResult {
  minecraftDir: string;
  official: boolean;
  tlauncher: boolean;
  installed: boolean;
  packVersion: number;
}

export interface InstallResult {
  packVersion: number;
  official: boolean;
  tlauncher: boolean;
  installerOutdated: boolean;
  installerUrl: string;
}

export interface ProgressEvent {
  done: number;
  total: number;
  current: string;
}

export interface AppBindings {
  Detect(): Promise<DetectResult>;
  ChooseDir(): Promise<string>;
  Install(): Promise<InstallResult>;
  Uninstall(): Promise<void>;
  OpenLogFolder(): Promise<void>;
  Version(): Promise<string>;
}

export interface WailsRuntime {
  EventsOn(name: string, callback: (...data: unknown[]) => void): () => void;
  BrowserOpenURL(url: string): void;
  Quit(): void;
}

export interface Bridge {
  app: AppBindings;
  runtime: WailsRuntime;
}

declare global {
  interface Window {
    go?: { main?: { App?: AppBindings } };
    runtime?: WailsRuntime;
  }
}

export interface LoadedBridge {
  bridge: Bridge;
  available: boolean;
}

function unavailable(): Promise<never> {
  return Promise.reject(new Error(JSON.stringify({ code: "unknown" })));
}

const unavailableBridge: Bridge = {
  app: {
    Detect: unavailable,
    ChooseDir: unavailable,
    Install: unavailable,
    Uninstall: unavailable,
    OpenLogFolder: unavailable,
    Version: unavailable,
  },
  runtime: {
    EventsOn: () => () => undefined,
    BrowserOpenURL: () => undefined,
    Quit: () => undefined,
  },
};

export async function loadBridge(): Promise<LoadedBridge> {
  const app = window.go?.main?.App;
  const runtime = window.runtime;
  if (app && runtime) {
    return { bridge: { app, runtime }, available: true };
  }
  if (import.meta.env.DEV) {
    const mock = await import("./mock");
    return { bridge: mock.createMockBridge(new URLSearchParams(window.location.search)), available: true };
  }
  return { bridge: unavailableBridge, available: false };
}

export function codeFromError(error: unknown): string {
  const raw = error instanceof Error ? error.message : typeof error === "string" ? error : "";
  try {
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed === "object" && parsed !== null && "code" in parsed && typeof parsed.code === "string" && parsed.code !== "") {
      return parsed.code;
    }
  } catch {
    return "unknown";
  }
  return "unknown";
}

export function isProgressEvent(value: unknown): value is ProgressEvent {
  if (typeof value !== "object" || value === null) {
    return false;
  }
  return "done" in value && typeof value.done === "number"
    && "total" in value && typeof value.total === "number"
    && "current" in value && typeof value.current === "string";
}
