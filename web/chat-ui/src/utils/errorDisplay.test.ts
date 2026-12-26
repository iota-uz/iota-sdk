import { describe, expect, it } from 'vitest';
import { AppletRPCException } from '../data/applet-rpc';
import { normalizeRPCError } from './errorDisplay';

describe('normalizeRPCError', () => {
  it('names an HTTP refusal as a refusal, not as a server error', () => {
    // False green on isPermissionDenied alone: it hid the retry button while the text still asked to retry.
    const refusal = normalizeRPCError(new AppletRPCException({ code: 'http_error', message: 'HTTP 403', details: { status: 403 } }), 'x');
    expect(refusal).toMatchObject({ code: 'forbidden', isPermissionDenied: true, retryable: false });
    const failure = normalizeRPCError(new AppletRPCException({ code: 'http_error', message: 'HTTP 502', details: { status: 502 } }), 'x');
    expect(failure).toMatchObject({ code: 'http_error', isPermissionDenied: false });
  });
});
