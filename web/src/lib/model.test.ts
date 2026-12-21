import { describe, it, expect } from 'vitest';
import { restoreProfile, mergeSelection, visibleNotifications, shareURL } from './model';
describe('profile restoration', () => {
  it('restores only existing profiles', () => {
    expect(restoreProfile('a', [{ id: 'a' }])).toBe('a');
    expect(restoreProfile('deleted', [{ id: 'a' }, { id: 'b' }])).toBe('');
  });
  it('selects the sole profile when a browser has no valid remembered choice', () => {
    expect(restoreProfile(null, [{ id: 'a' }])).toBe('a');
    expect(restoreProfile('deleted', [{ id: 'a' }])).toBe('a');
    expect(restoreProfile(null, [])).toBe('');
  });
});
describe('playlist selections', () => {
  it('selects everything initially and preserves explicit opt-outs as pages arrive', () => {
    expect(mergeSelection({}, [{ id: 'a' }, { id: 'b' }])).toEqual({ a: true, b: true });
    expect(mergeSelection({ a: false, b: true }, [{ id: 'a' }, { id: 'b' }, { id: 'c' }])).toEqual({
      a: false,
      b: true,
      c: true
    });
  });
});
describe('notifications', () => {
  it('does not include hidden severity in unread badge', () => {
    expect(
      visibleNotifications(
        [
          { id: 'a', level: 'debug', read: false },
          { id: 'b', level: 'error', read: false }
        ],
        ['error']
      ).map((n) => n.id)
    ).toEqual(['b']);
  });
});
it('preserves an HTTP URL from phone share text without accepting scripts', () => {
  expect(
    shareURL(new URLSearchParams('text=Watch+https%3A%2F%2Fexample.org%2Fwatch%3Fv%3Da'))
  ).toBe('https://example.org/watch?v=a');
  expect(shareURL(new URLSearchParams('url=javascript%3Aalert(1)'))).toBe('');
});
it('retains explicit selection decisions when async items gain thumbnails', () => {
  expect(mergeSelection({ a: false }, [{ id: 'a' }, { id: 'b' }])).toEqual({ a: false, b: true });
});
it('filters never mutate read state', () => {
  const notes = [
    { level: 'debug', read: false },
    { level: 'info', read: true }
  ];
  visibleNotifications(notes, ['info']);
  expect(notes[0].read).toBe(false);
});

it('select-none intent excludes newly discovered playlist items', () => {
  expect(mergeSelection({ a: false }, [{ id: 'a' }, { id: 'b' }], false)).toEqual({
    a: false,
    b: false
  });
});
