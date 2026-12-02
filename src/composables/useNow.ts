import { onBeforeUnmount, onMounted, ref } from "vue";

// useNow ticks so relative labels ("2m ago") stay true without a refetch.
export function useNow(everyMs = 30_000) {
  const now = ref(new Date());
  let timer: ReturnType<typeof setInterval> | undefined;
  onMounted(() => {
    timer = setInterval(() => (now.value = new Date()), everyMs);
  });
  onBeforeUnmount(() => clearInterval(timer));
  return now;
}
