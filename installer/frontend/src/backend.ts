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

export async function loadBridge(): Promise<Bridge> {
  const app = window.go?.main?.App;
  const runtime = window.runtime;
  if (app && runtime) {
    return { app, runtime };
  }
  const mock = await import("./mock");
  return mock.createMockBridge(new URLSearchParams(window.location.search));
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
