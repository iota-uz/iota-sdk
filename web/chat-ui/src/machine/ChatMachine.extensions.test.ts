import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import type { ChatDataSource } from '../types';
import type { Extensions } from '../types/iota';
import type { RateLimiter } from '../utils/RateLimiter';
import { ChatMachine } from './ChatMachine';

const dataSource = {} as ChatDataSource;
const rateLimiter = { canMakeRequest: () => true, getTimeUntilNextRequest: () => 0 } as unknown as RateLimiter;
const limits = { policyMaxTokens: 1, modelMaxTokens: 2, effectiveMaxTokens: 3, completionReserveTokens: 4 };
const originalWindow = Object.getOwnPropertyDescriptor(globalThis, 'window');

function installWindow(extensions?: Extensions): void {
  Object.defineProperty(globalThis, 'window', {
    value: extensions ? { __APPLET_CONTEXT__: { extensions } } : {},
    configurable: true,
    writable: true,
  });
}

describe('ChatMachine server settings', () => {
  beforeEach(() => installWindow());
  afterEach(() => {
    if (originalWindow) Object.defineProperty(globalThis, 'window', originalWindow);
    else Reflect.deleteProperty(globalThis, 'window');
  });

  it('takes reasoning options and debug limits from the context the host passes', () => {
    const machine = new ChatMachine({
      dataSource,
      rateLimiter,
      extensions: { llm: { reasoningEffortOptions: ['low', 'high'] }, debug: { limits } },
    });

    expect(machine.getSessionSnapshot().reasoningEffortOptions).toEqual(['low', 'high']);
    expect(machine.getSessionSnapshot().debugLimits).toEqual(limits);
    machine.setReasoningEffort('high');
    expect(machine.getSessionSnapshot().reasoningEffort).toBe('high');
  });

  it('falls back to the context on the window', () => {
    installWindow({ llm: { reasoningEffortOptions: ['medium'] } });

    const machine = new ChatMachine({ dataSource, rateLimiter });

    expect(machine.getSessionSnapshot().reasoningEffortOptions).toEqual(['medium']);
  });
});
