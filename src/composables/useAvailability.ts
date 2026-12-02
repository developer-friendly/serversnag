import { useQuery, useQueryClient } from "@tanstack/vue-query";
import { onBeforeUnmount, onMounted, ref } from "vue";
import { api, apiPrefix } from "../lib/api";
import { applyChange } from "../lib/availability";
import { openLiveStream } from "../lib/liveStream";
import type { AvailabilityResponse, CellBody } from "../lib/types";

const key = ["availability"] as const;

// useAvailability serves the board: one GET, then live updates over SSE
// (openLiveStream reconnects after a deploy); while it is down the query polls.
export function useAvailability() {
  const qc = useQueryClient();
  const live = ref(false);
  // ponytail: also polls (slowly) while live, because the verdict text carries the check age.
  const query = useAvailabilitySnapshot(() => (live.value ? 60_000 : 30_000));

  let close: (() => void) | undefined;
  let refresh: ReturnType<typeof setTimeout> | undefined;
  onMounted(() => {
    close = openLiveStream(`${apiPrefix}/availability/stream`, {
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
  });
  onBeforeUnmount(() => {
    close?.();
    clearTimeout(refresh);
  });

  return { data: query.data, isLoading: query.isLoading, error: query.error, live };
}

// useAvailabilitySnapshot is the board without the live stream, for pages that
// only need the type and location lists.
export function useAvailabilitySnapshot(refetchInterval: () => number | false = () => false) {
  return useQuery({
    queryKey: key,
    queryFn: () => api.get("availability").json<AvailabilityResponse>(),
    staleTime: 30_000,
    enabled: !import.meta.env.SSR,
    refetchInterval,
  });
}
