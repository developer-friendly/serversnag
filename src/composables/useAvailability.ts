import { useQuery, useQueryClient } from "@tanstack/vue-query";
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { apiPrefix, fetchBoard, isUnknownProvider } from "../lib/api";
import { applyChange } from "../lib/availability";
import { openLiveStream } from "../lib/liveStream";
import { pollInterval, providerQuery } from "../lib/providers";
import type { AvailabilityResponse, CellBody } from "../lib/types";

export const boardKey = (provider: string) => ["availability", provider] as const;

// useAvailability serves one provider's board: one GET, then live updates over SSE
// (openLiveStream reconnects after a deploy); while it is down the query polls.
// untracked: the API says it does not track the provider, so nothing polls or
// streams; should it answer again, the stream opens again.
export function useAvailability(provider: string) {
  const qc = useQueryClient();
  const key = boardKey(provider);
  const live = ref(false);
  // ponytail: also polls (slowly) while live, because the verdict text carries the check age.
  const query = useAvailabilitySnapshot(provider, (err) => pollInterval(live.value, isUnknownProvider(err)));
  const untracked = computed(() => isUnknownProvider(query.error.value));

  let close: (() => void) | undefined;
  let refresh: ReturnType<typeof setTimeout> | undefined;
  const stop = () => {
    close?.();
    close = undefined;
    clearTimeout(refresh);
    live.value = false;
  };
  const open = () => {
    const search = new URLSearchParams(providerQuery(provider)).toString();
    close = openLiveStream(`${apiPrefix}/availability/stream${search && `?${search}`}`, {
      live: (on) => (live.value = on),
      snapshot: (data) => {
        qc.setQueryData<AvailabilityResponse>(key, JSON.parse(data));
        live.value = true;
      },
      change: (data) => {
        const cell = JSON.parse(data) as CellBody;
        qc.setQueryData<AvailabilityResponse>(key, (old) => old && applyChange(old, cell));
        // The verdict comes from the API: refetch it once a burst of changes settles,
        // jittered so every open tab does not ask at the same instant.
        clearTimeout(refresh);
        refresh = setTimeout(() => void qc.invalidateQueries({ queryKey: key }), 2_000 + Math.random() * 3_000);
      },
    });
  };
  onMounted(() => watch(untracked, (gone) => (gone ? stop() : open()), { immediate: true }));
  onBeforeUnmount(stop);

  return { data: query.data, isLoading: query.isLoading, error: query.error, live, untracked };
}

// useAvailabilitySnapshot is one provider's board without the live stream, for
// pages that only need the lists.
export function useAvailabilitySnapshot(provider: string, refetchInterval: (error: Error | null) => number | false = () => false) {
  return useQuery({
    queryKey: boardKey(provider),
    queryFn: () => fetchBoard(provider),
    staleTime: 30_000,
    enabled: !import.meta.env.SSR,
    refetchInterval: (q) => refetchInterval(q.state.error),
    retry: (count, err) => !isUnknownProvider(err) && count < 3,
  });
}
