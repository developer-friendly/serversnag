import { useQueries } from "@tanstack/vue-query";
import { computed, toValue, type MaybeRefOrGetter } from "vue";
import { fetchBoard, isUnknownProvider } from "../lib/api";
import type { AvailabilityResponse } from "../lib/types";
import { boardKey } from "./useAvailability";

// useBoards loads one board per provider id (the manage page: every provider an
// alert watches, plus the picker's), sharing the cache with useAvailability.
// untracked: the ids the API says it does not track.
export function useBoards(providers: MaybeRefOrGetter<string[]>) {
  const results = useQueries({
    queries: computed(() =>
      toValue(providers).map((id) => ({
        queryKey: boardKey(id),
        queryFn: () => fetchBoard(id),
        staleTime: 30_000,
        enabled: !import.meta.env.SSR,
        retry: (count: number, err: unknown) => !isUnknownProvider(err) && count < 3,
      })),
    ),
  });
  return {
    boards: computed<Record<string, AvailabilityResponse | undefined>>(() =>
      Object.fromEntries(toValue(providers).map((id, i) => [id, results.value[i]?.data])),
    ),
    untracked: computed(() => toValue(providers).filter((_, i) => isUnknownProvider(results.value[i]?.error))),
  };
}
