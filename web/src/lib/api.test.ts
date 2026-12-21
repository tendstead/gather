import { afterEach, expect, it, vi } from 'vitest';
import { requestID } from './api';

afterEach(() => vi.unstubAllGlobals());

it('creates an unpredictable UUID on trusted HTTP without randomUUID', () => {
  const random = vi.fn((buffer: Uint8Array) => {
    buffer.set(Array.from({ length: 16 }, (_, index) => index));
    return buffer;
  });
  vi.stubGlobal('crypto', { getRandomValues: random });
  expect(requestID()).toBe('00010203-0405-4607-8809-0a0b0c0d0e0f');
  expect(random).toHaveBeenCalledOnce();
});

it('uses the native UUID generator when available', () => {
  vi.stubGlobal('crypto', { randomUUID: () => 'native-request-id' });
  expect(requestID()).toBe('native-request-id');
});
