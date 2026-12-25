import { useQuery } from '@tanstack/react-query';
import { http, type Schemas } from '@/api/client';
import { availabilityPath } from '@/features/booking/use-live-availability';
import { addDays, today } from '@/lib/format';

type Provider = Schemas['ProviderPage'];
type Slot = Schemas['TimeSlot'];

/** The first free times of a service: up to `count` on the first day that has any, within two weeks. */
export function useNextFree(provider: Provider | undefined, service: Schemas['Service'] | undefined, count: number) {
  const from = today(provider?.timezone);
  return useQuery({
    queryKey: ['get', availabilityPath, 'next', provider?.id, service?.id, from, count],
    enabled: provider !== undefined && service !== undefined,
    staleTime: 60_000,
    queryFn: async (): Promise<Slot[]> => {
      const path = { providerId: provider!.id };
      const to = addDays(from, Math.min(13, provider!.rules.max_advance_days));
      const days = await http.GET('/api/providers/{providerId}/availability/days', { params: { path, query: { from, to, service_id: service!.id } } });
      const first = days.data?.days.find((d) => d.free_slots > 0);
      if (!first) return [];
      const slots = await http.GET('/api/providers/{providerId}/availability', { params: { path, query: { date: first.date, service_id: service!.id } } });
      const free = slots.data?.slots ?? [];
      // Spread over the day, so that three choices are three different choices.
      const step = Math.max(1, Math.floor(free.length / count));
      return Array.from({ length: Math.min(count, free.length) }, (_, i) => free[i * step]);
    }
  });
}

export const bookingAddress = (provider: Provider, service: Schemas['Service'], slot?: Slot) =>
  `/p/${provider.slug}/book?${new URLSearchParams({ service: service.id, ...(slot && { date: slot.date, time: `${slot.start_time}-${slot.end_time}` }) })}`;
