import { useQuery } from "@tanstack/vue-query";
import { ref } from "vue";
import { api, apiError } from "../lib/api";
import { track } from "../lib/analytics";
import { PushError, subscribePush } from "../lib/push";
import { setupReducer, type SetupEvent, type SetupState } from "../lib/alertSetup";
import type { CreateRequest, CreateResponse, MetaResponse, Watch } from "../lib/types";

export interface SetupInput {
  channel: string;
  target: string;
  watches: Watch[];
  altcha: () => Promise<string>;
}

export function useAlertSetup() {
  const meta = useQuery({
    queryKey: ["meta"],
    queryFn: () => api.get("meta").json<MetaResponse>(),
    staleTime: Infinity,
    enabled: !import.meta.env.SSR,
  });
  const state = ref<SetupState>({ kind: "editing" });
  const send = (e: SetupEvent) => (state.value = setupReducer(state.value, e));

  async function submit(input: SetupInput): Promise<boolean> {
    if (state.value.kind === "submitting") return false;
    send({ type: "submit" });
    try {
      // The push prompt must open inside the click, before any other await.
      const target = input.channel === "webpush" ? await subscribePush(meta.data.value?.vapid_public_key ?? "") : input.target;
      const body: CreateRequest = { channel: input.channel, target, watches: input.watches, altcha: await input.altcha() };
      const res = await api.post("subscriptions", { json: body, timeout: 20_000 }).json<CreateResponse>();
      send({ type: "response", body: res });
      track("alert_setup_completed", { channel: input.channel, watches: input.watches.length, next: res.next.kind });
      return true;
    } catch (err) {
      send({ type: "error", message: err instanceof PushError ? err.message : await apiError(err) });
      // The reason is a fixed code (a browser error name at most), never user input.
      track("alert_setup_failed", { channel: input.channel, reason: err instanceof PushError ? err.reason : "api" });
      return false;
    }
  }

  return { meta, state, submit };
}
