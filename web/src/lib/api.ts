export class APIError extends Error {
  constructor(
    message: string,
    public status: number,
    public details: Record<string, unknown>
  ) {
    super(message);
  }
}
export async function api<T>(
  path: string,
  user: string,
  method = 'GET',
  body?: unknown,
  key?: string
): Promise<T> {
  const headers: Record<string, string> = { 'X-Gather-User': user };
  if (method !== 'GET') {
    headers['Content-Type'] = 'application/json';
    headers['X-Gather-Request'] = '1';
  }
  if (key) headers['Idempotency-Key'] = key;
  const response = await fetch(`/api${path}`, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body)
  });
  const data = await response.json().catch(() => ({ error: `HTTP ${response.status}` }));
  if (!response.ok)
    throw new APIError(data.error ?? `HTTP ${response.status}`, response.status, data);
  return data as T;
}
export const attachment = (path: string, user: string) =>
  `/api${path}?user=${encodeURIComponent(user)}`;

export function requestID() {
  if (typeof crypto.randomUUID === 'function') return crypto.randomUUID();
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  const hex = Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}
