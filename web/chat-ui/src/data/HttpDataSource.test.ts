// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { HttpDataSource } from './HttpDataSource';
describe('HttpDataSource RPC headers', () => {
 it('sends a single content-type when the transport supplies a lower-case one', async () => {
  // False green: checking only the default header would miss the transport's lower-cased duplicate.
  const fetcher = vi.fn((_input: RequestInfo | URL, _init?: RequestInit) => Promise.resolve(new Response('{}', { status: 200 })));
  const source = new HttpDataSource({ baseUrl: '', rpcEndpoint: '/rpc', fetcher });
  void source.fetchSession('s').catch(() => undefined);
  await Promise.resolve();
  const call = fetcher.mock.calls[0];
  expect(call).toBeDefined();
  const headers = new Headers(call?.[1]?.headers);
  expect(headers.get('content-type')).toBe('application/json');
 });
});
