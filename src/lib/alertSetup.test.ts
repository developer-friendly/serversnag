import { describe, expect, it } from "vitest";
import { randomTopic, setupReducer, toggleWatch, type SetupState } from "./alertSetup";
import type { CreateResponse } from "./types";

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
