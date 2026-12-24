import { act, renderHook, waitFor } from '@testing-library/react';
import { queryClient } from '@/lib/query';
import { useLiveAvailability } from './use-live-availability';

class FakeEventSource {
  static open: FakeEventSource[] = [];
  onopen?: () => void;
  onerror?: () => void;
  private change?: () => void;
  closed = false;
  constructor(readonly url: string) {
    FakeEventSource.open.push(this);
  }
  addEventListener(_: string, listener: () => void) {
    this.change = listener;
  }
  emit() {
    this.change?.();
  }
  close() {
    this.closed = true;
  }
}

beforeEach(() => {
  FakeEventSource.open = [];
  vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => vi.unstubAllGlobals());

it('refreshes free times when the server says so, and reports when that stops working', async () => {
  const key = ['get', '/api/providers/{providerId}/availability', {}];
  const other = ['get', '/api/providers/{providerId}', {}];
  queryClient.setQueryData(key, {});
  queryClient.setQueryData(other, {});
  const { result, unmount } = renderHook(() => useLiveAvailability('p1'));
  const [source] = FakeEventSource.open;
  expect(source.url).toBe('/api/providers/p1/availability/stream');
  expect(result.current).toBe(false);
  act(() => source.onopen?.());
  expect(result.current).toBe(true);
  source.emit();
  source.emit();
  await waitFor(() => expect(queryClient.getQueryState(key)?.isInvalidated).toBe(true));
  expect(queryClient.getQueryState(other)?.isInvalidated).toBe(false);
  act(() => source.onerror?.());
  expect(result.current).toBe(false);
  unmount();
  expect(source.closed).toBe(true);
});

it('does nothing for a business the public cannot see', () => {
  renderHook(() => useLiveAvailability(''));
  expect(FakeEventSource.open).toHaveLength(0);
});
