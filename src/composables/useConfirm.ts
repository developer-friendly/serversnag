import { ref } from "vue";
import { track } from "../lib/analytics";
import { api, apiError } from "../lib/api";

export type ConfirmState = { kind: "ready" } | { kind: "sending" } | { kind: "done"; manageUrl: string } | { kind: "error"; message: string };

// useConfirm posts the email token only when asked: link scanners that run
// JavaScript must not be able to confirm on the user's behalf.
export function useConfirm(token: string) {
  const state = ref<ConfirmState>({ kind: "ready" });

  async function confirm() {
    if (state.value.kind === "sending" || state.value.kind === "done") return;
    state.value = { kind: "sending" };
    try {
      const body = await api.post("subscriptions/confirm", { json: { token } }).json<{ manage_url: string }>();
      state.value = { kind: "done", manageUrl: body.manage_url };
      track("alert_email_confirmed");
    } catch (err) {
      state.value = { kind: "error", message: await apiError(err) };
    }
  }

  return { state, confirm };
}
