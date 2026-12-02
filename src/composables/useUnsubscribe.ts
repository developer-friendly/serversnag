import { ref } from "vue";
import { track } from "../lib/analytics";
import { api, apiError } from "../lib/api";

export type UnsubscribeState = { kind: "ready" } | { kind: "sending" } | { kind: "done" } | { kind: "error"; message: string };

// useUnsubscribe posts only when asked, like useConfirm: a link scanner that
// runs JavaScript must not stop someone's alerts.
export function useUnsubscribe(token: string) {
  const state = ref<UnsubscribeState>({ kind: "ready" });

  async function unsubscribe() {
    if (state.value.kind === "sending" || state.value.kind === "done") return;
    state.value = { kind: "sending" };
    try {
      await api.post("unsubscribe", { searchParams: { t: token } }).json<{ ok: boolean }>();
      state.value = { kind: "done" };
      track("alerts_unsubscribed");
    } catch (err) {
      state.value = { kind: "error", message: await apiError(err) };
    }
  }

  return { state, unsubscribe };
}
