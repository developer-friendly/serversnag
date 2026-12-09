import { describe, expect, it, vi } from "vitest";
import { copyText } from "./copy";

describe("copyText", () => {
  it("says true when the clipboard takes the text", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    expect(await copyText("abc", { writeText })).toBe(true);
    expect(writeText).toHaveBeenCalledWith("abc");
  });
  it("says false when the clipboard refuses", async () => {
    expect(await copyText("abc", { writeText: vi.fn().mockRejectedValue(new Error("denied")) })).toBe(false);
  });
  it("says false when there is no clipboard", async () => {
    expect(await copyText("abc", undefined)).toBe(false);
  });
});
