import type { Schemas } from '@/api/client';
import { addDays, today } from '@/lib/format';

export const day = (n: number) => addDays(today(), n);

export const provider: Schemas['ProviderPage'] = {
  id: '7d3c2f6e-1d2a-4c55-9a8e-3b8f1f0a9b11',
  slug: 'salon-melati',
  business_name: 'Salon Melati',
  category: { slug: 'kecantikan', name_id: 'Kecantikan & rambut', name_en: 'Beauty & hair' },
  city: 'Bandung',
  description: '',
  rating_avg: 4.5,
  rating_count: 2,
  address: 'Jl. Melati 1',
  phone: '022 555',
  timezone: 'Asia/Jakarta',
  timezone_label: 'WIB',
  rules: { min_notice_minutes: 120, max_advance_days: 60, buffer_minutes: 0, cancellation_cutoff_hours: 24, allow_series: false },
  photos: [],
  services: [
    { id: '7d3c2f6e-1d2a-4c55-9a8e-000000000001', name: 'Potong rambut', description: '', duration: 60, price: 150000, is_active: true, sort_order: 0 },
    { id: '7d3c2f6e-1d2a-4c55-9a8e-000000000002', name: 'Konsultasi', description: '', duration: 30, price: 0, is_active: true, sort_order: 0 }
  ],
  opening_hours: [{ day_of_week: 1, start_time: '09:00', end_time: '17:00' }],
  staff: [{ id: '7d3c2f6e-1d2a-4c55-9a8e-0000000000a1', name: '', service_ids: ['7d3c2f6e-1d2a-4c55-9a8e-000000000001', '7d3c2f6e-1d2a-4c55-9a8e-000000000002'] }]
};

export function booking(changes: Partial<Schemas['CustomerBooking']> = {}): Schemas['CustomerBooking'] {
  return {
    id: 12,
    provider_id: provider.id,
    provider_slug: provider.slug,
    provider_name: provider.business_name,
    provider_phone: provider.phone,
    address: provider.address,
    service_id: provider.services[0].id,
    service_name: 'Potong rambut',
    staff_id: provider.staff[0].id,
    booking_date: day(5),
    start_time: '10:00',
    end_time: '11:00',
    starts_at: `${day(5)}T03:00:00Z`,
    ends_at: `${day(5)}T04:00:00Z`,
    timezone: 'Asia/Jakarta',
    timezone_label: 'WIB',
    customer_name: 'Budi',
    price: 150000,
    discount: 0,
    status: 'confirmed',
    payment_status: 'paid',
    is_offer: false,
    terms: { deadline: `${day(4)}T03:00:00Z`, can_cancel: true, refund_amount: 150000, can_reschedule: true, reschedules_left: 2, can_review: false },
    created_at: `${day(0)}T00:00:00Z`,
    ...changes
  };
}
