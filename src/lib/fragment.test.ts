import { describe, expect, it } from "vitest";
import { readFragmentToken } from "./fragment";

describe("readFragmentToken", () => {
  it.each([
    ["#t=abc", "abc"],
    ["#t=a.b_c-d", "a.b_c-d"],
    ["#x=1", null],
    ["#t=", null],
    ["", null],
  ])("%s → %s", (hash, want) => {
    expect(readFragmentToken(hash)).toBe(want);
  });
});
