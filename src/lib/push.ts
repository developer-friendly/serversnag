// PushError carries copy meant for the user and a short reason for analytics.
export class PushError extends Error {
  constructor(
    message: string,
    readonly reason: string,
  ) {
    super(message);
  }
}

export interface PushEnv {
  supported: boolean;
  ios: boolean;
  brave: boolean;
}

// pushFailure picks the message for a setup that failed at `stage`. Each one
// names the next step, because the fix differs per browser.
export function pushFailure(stage: "unsupported" | "denied" | "dismissed" | "subscribe", env: PushEnv, cause?: unknown): PushError {
  switch (stage) {
    case "unsupported":
      return env.ios
        ? new PushError(
            "On iPhone and iPad, browser alerts only work from the Home Screen. Tap Share, then Add to Home Screen, and set up your alert in the app that appears.",
            "ios_not_installed",
          )
        : new PushError("This browser can't show alerts. Pick another channel.", "unsupported");
    case "denied":
      return new PushError(
        "Notifications are blocked for this site. Allow them from the icon next to the address bar, then submit again.",
        "denied",
      );
    case "dismissed":
      return new PushError("Allow notifications when your browser asks, then submit again.", "dismissed");
    case "subscribe": {
      const name = cause instanceof Error ? cause.name : "unknown";
      return env.brave
        ? new PushError(
            'Brave blocks browser alerts until you turn on "Use Google services for push messaging" in brave://settings/privacy. Turn it on, restart Brave, then submit again.',
            `brave_${name}`,
          )
        : new PushError("Your browser refused to turn on alerts. Check that notifications are allowed for it in your system settings, or pick another channel.", `subscribe_${name}`);
    }
  }
}

function pushEnv(): PushEnv {
  const ua = navigator.userAgent;
  return {
    supported: "serviceWorker" in navigator && "PushManager" in window && "Notification" in window,
    // iPadOS reports a Mac user agent; touch points tell them apart.
    ios: /iPad|iPhone|iPod/.test(ua) || (/Macintosh/.test(ua) && navigator.maxTouchPoints > 1),
    brave: "brave" in navigator,
  };
}

// subscribePush asks for permission, registers the service worker and returns
// the push subscription JSON the API stores as the target. Call it straight
// from a click handler: browsers only show the prompt after a user gesture.
export async function subscribePush(vapidKey: string): Promise<string> {
  const env = pushEnv();
  if (!env.supported) throw pushFailure("unsupported", env);
  const permission = Notification.requestPermission();
  const reg = navigator.serviceWorker.register("/sw.js");
  const answer = await permission;
  if (answer !== "granted") throw pushFailure(answer === "denied" ? "denied" : "dismissed", env);
  try {
    await reg;
    const ready = await navigator.serviceWorker.ready;
    const opts = { userVisibleOnly: true, applicationServerKey: fromBase64Url(vapidKey) };
    const sub = await ready.pushManager.subscribe(opts).catch(async (err: unknown) => {
      // A subscription made under an older server key blocks a new one: drop it and retry once.
      const old = await ready.pushManager.getSubscription();
      if (!old) throw err;
      await old.unsubscribe();
      return ready.pushManager.subscribe(opts);
    });
    return JSON.stringify(sub.toJSON());
  } catch (err) {
    throw pushFailure("subscribe", env, err);
  }
}

function fromBase64Url(s: string): Uint8Array<ArrayBuffer> {
  const bin = atob(s.replace(/-/g, "+").replace(/_/g, "/").padEnd(Math.ceil(s.length / 4) * 4, "="));
  return Uint8Array.from(bin, (c) => c.charCodeAt(0));
}
