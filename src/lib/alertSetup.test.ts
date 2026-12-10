import { describe, expect, it } from "vitest";
import { addWatches, randomTopic, sameWatch, setupReducer, stopWatchingLabel, toggleWatch, watchesFor, watchLabel, type SetupState } from "./alertSetup";
import { pairIndex } from "./board";
import { hetznerBoard, ovhBoard } from "./fixtures";
import type { AvailabilityResponse, CreateResponse, Watch } from "./types";

describe("randomTopic", () => {
  it("is serversnag- plus 10 lowercase letters or digits, different every time", () => {
    const a = randomTopic();
    expect(a).toMatch(/^serversnag-[a-z0-9]{10}$/);
    expect(randomTopic()).not.toBe(a);
  });
});

const body = (over: Partial<CreateResponse>): CreateResponse => ({
  id: "0ABC",
  status: "active",
  next: { kind: "done", url: "" },
  manage_url: "https://serversnag.com/manage/#t=x",
  webhook_secret: "",
  ...over,
});

describe("setupReducer", () => {
  const editing: SetupState = { kind: "editing" };
  const submitting = setupReducer(editing, { type: "submit" });

  it("moves to submitting on submit", () => {
    expect(submitting).toEqual({ kind: "submitting" });
  });
  it("asks the user to check their inbox", () => {
    expect(setupReducer(submitting, { type: "response", body: body({ status: "pending", next: { kind: "check_email", url: "" } }) })).toEqual({ kind: "check_email" });
  });
  it("hands over the Telegram link", () => {
    const url = "https://t.me/serversnag_bot?start=tok";
    expect(setupReducer(submitting, { type: "response", body: body({ status: "pending", next: { kind: "open_url", url } }) })).toEqual({ kind: "open_url", url });
  });
  it("shows the manage link and the secret when done", () => {
    expect(setupReducer(submitting, { type: "response", body: body({ webhook_secret: "s3cret" }) })).toEqual({
      kind: "done",
      manageUrl: "https://serversnag.com/manage/#t=x",
      secret: "s3cret",
    });
  });
  it("keeps the API's error text and lets the user edit again", () => {
    const failed = setupReducer(submitting, { type: "error", message: "That doesn't look right." });
    expect(failed).toEqual({ kind: "error", message: "That doesn't look right." });
    expect(setupReducer(failed, { type: "submit" })).toEqual({ kind: "submitting" });
  });
  it("ignores a second submit while one is in flight", () => {
    expect(setupReducer(submitting, { type: "submit" })).toBe(submitting);
  });
});

describe("toggleWatch", () => {
  const w = (i: number) => ({ server_type: `cx${i}`, location: "fsn1" });
  it("adds, then removes the same pair", () => {
    const one = toggleWatch([], w(1));
    expect(one).toEqual([w(1)]);
    expect(toggleWatch(one, { ...w(1) })).toEqual([]);
  });
  it("refuses the 51st pair", () => {
    const fifty = Array.from({ length: 50 }, (_, i) => w(i));
    expect(toggleWatch(fifty, w(99))).toHaveLength(50);
    expect(toggleWatch(fifty, w(0))).toHaveLength(49);
  });
});

describe("sameWatch", () => {
  it("treats a watch without a provider as Hetzner's", () => {
    expect(sameWatch({ server_type: "cax11", location: "fsn1" }, { server_type: "cax11", location: "fsn1", provider: "hetzner" })).toBe(true);
  });
  it("tells the same plan code and place under another provider apart", () => {
    expect(sameWatch({ server_type: "x", location: "fra" }, { server_type: "x", location: "fra", provider: "ovh" })).toBe(false);
  });
});

describe("toggleWatch with providers", () => {
  const ovh: Watch = { provider: "ovh", server_type: "x", location: "fra" };
  const hz: Watch = { server_type: "x", location: "fra" };
  it("keeps the provider of what it adds and removes only the matching provider's", () => {
    const both = toggleWatch([hz], ovh);
    expect(both).toEqual([hz, ovh]);
    expect(toggleWatch(both, { ...ovh })).toEqual([hz]);
  });
});

describe("watchesFor", () => {
  const board = ovhBoard();
  const idx = pairIndex(board.cells);
  const ks2 = board.groups![0]!.rows[1]!;
  it("anywhere: one * watch per plan code of the row", () => {
    expect(watchesFor(ks2, "*", "ovh", idx)).toEqual([
      { provider: "ovh", server_type: "24sk202", location: "*" },
      { provider: "ovh", server_type: "24sk203", location: "*" },
    ]);
  });
  it("a place: the one watch of that cell's plan code", () => {
    expect(watchesFor(ks2, "gra", "ovh", idx)).toEqual([{ provider: "ovh", server_type: "24sk202", location: "gra" }]);
  });
  it("a place with no cell: nothing", () => {
    expect(watchesFor(ks2, "rbx", "ovh", idx)).toEqual([]);
  });
});

describe("addWatches", () => {
  const w = (i: number): Watch => ({ provider: "ovh", server_type: `p${i}`, location: "fra" });
  const many = (n: number) => Array.from({ length: n }, (_, i) => w(i));
  it("adds none when an Any does not all fit", () => {
    const cur = many(49);
    const r = addWatches(cur, [w(100), w(101)]);
    expect(r.overflow).toBe(true);
    expect(r.watches).toBe(cur);
  });
  it("counts only what is new", () => {
    const r = addWatches(many(49), [w(0), w(100)]);
    expect(r.overflow).toBe(false);
    expect(r.watches).toHaveLength(50);
  });
  it("changes nothing, without overflow, when everything is there", () => {
    const cur = many(50);
    expect(addWatches(cur, [w(3), w(4)])).toEqual({ watches: cur, overflow: false });
  });
});

const ovh = ovhBoard();
const syd: AvailabilityResponse = JSON.parse(JSON.stringify(ovh).replaceAll("24sk202", "24sk202-syd"));
syd.locations.push({ name: "syd", city: "Sydney", country: "AU" });
const hz = hetznerBoard();

describe("watchLabel", () => {
  it("names a one-code row and its city", () => {
    expect(watchLabel({ provider: "ovh", server_type: "24sk102", location: "fra" }, ovh, "datacenter")).toBe("KS-1 · Frankfurt");
  });
  it("adds the plan code when the row has several", () => {
    expect(watchLabel({ provider: "ovh", server_type: "24sk202-syd", location: "*" }, syd, "datacenter")).toBe("KS-2 · any datacenter · 24sk202-syd");
    expect(watchLabel({ provider: "ovh", server_type: "24sk202-syd", location: "syd" }, syd, "datacenter")).toBe("KS-2 · Sydney · 24sk202-syd");
  });
  it("reads as today for Hetzner", () => {
    expect(watchLabel({ server_type: "cax21", location: "*" }, hz, "location")).toBe("CAX21 · any location");
    expect(watchLabel({ server_type: "cax21", location: "fsn1" }, hz, "location")).toBe("CAX21 · Falkenstein");
  });
  it("gives a plan on no board in capitals with the city when the board knows the location, else the code", () => {
    expect(watchLabel({ provider: "ovh", server_type: "24sk202-sgp", location: "fra" }, ovh, "datacenter")).toBe("24SK202-SGP · Frankfurt");
    expect(watchLabel({ provider: "ovh", server_type: "24sk202-sgp", location: "zzz" }, ovh, "datacenter")).toBe("24SK202-SGP · zzz");
    expect(watchLabel({ provider: "ovh", server_type: "24sk202-sgp", location: "fra" }, undefined, "datacenter")).toBe("24SK202-SGP · fra");
    expect(watchLabel({ provider: "ovh", server_type: "24sk202-sgp", location: "*" }, ovh, "datacenter")).toBe("24SK202-SGP · any datacenter");
  });
  it("keeps the city of a Hetzner server type that left the board", () => {
    expect(watchLabel({ server_type: "gone1", location: "fsn1" }, hz, "location")).toBe("GONE1 · Falkenstein");
  });
});

describe("stopWatchingLabel", () => {
  it("reads as today for Hetzner", () => {
    expect(stopWatchingLabel({ server_type: "cax21", location: "fsn1" }, hz, "location")).toBe("Stop watching CAX21 in Falkenstein");
    expect(stopWatchingLabel({ server_type: "cax21", location: "*" }, hz, "location")).toBe("Stop watching CAX21 in any location");
  });
  it("names a one-code row without its code", () => {
    expect(stopWatchingLabel({ provider: "ovh", server_type: "24sk102", location: "*" }, ovh, "datacenter")).toBe("Stop watching KS-1 in any datacenter");
  });
  it("brackets the plan code when the row has several", () => {
    expect(stopWatchingLabel({ provider: "ovh", server_type: "24sk202-syd", location: "syd" }, syd, "datacenter")).toBe(
      "Stop watching KS-2 (24sk202-syd) in Sydney",
    );
  });
  it("gives a plan on no board in capitals, as its chip does", () => {
    expect(stopWatchingLabel({ provider: "ovh", server_type: "24sk202-sgp", location: "fra" }, ovh, "datacenter")).toBe(
      "Stop watching 24SK202-SGP in Frankfurt",
    );
  });
});

describe("editing a draft never changes a watch's provider", () => {
  const draft: Watch[] = [
    { server_type: "cax11", location: "fsn1" },
    { provider: "ovh", server_type: "24sk102", location: "fra" },
    { provider: "ovh", server_type: "24sk202", location: "*" },
  ];
  it("addWatches keeps every existing watch as it came", () => {
    const r = addWatches(draft, [{ provider: "ovh", server_type: "cax11", location: "fsn1" }]);
    expect(r.watches.slice(0, 3)).toEqual(draft);
    expect(r.watches[3]).toEqual({ provider: "ovh", server_type: "cax11", location: "fsn1" });
  });
  it("toggleWatch removes only the watch of that provider", () => {
    expect(toggleWatch(draft, { provider: "ovh", server_type: "cax11", location: "fsn1" }).slice(0, 3)).toEqual(draft);
    expect(toggleWatch(draft, { server_type: "cax11", location: "fsn1" })).toEqual(draft.slice(1));
    expect(toggleWatch(draft, draft[1]!)).toEqual([draft[0], draft[2]]);
  });
});
