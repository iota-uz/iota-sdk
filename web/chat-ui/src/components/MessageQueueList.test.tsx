import { cleanup, fireEvent, render, screen } from '@solidjs/testing-library';
import { createSignal } from 'solid-js';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { QueuedMessage } from '../types';
import { IotaContextProvider } from '../context/IotaContext';
import type { IotaContext } from '../types/iota';
import { MessageQueueList } from './MessageQueueList';

afterEach(cleanup);

const context = { locale: { language: 'en', translations: {} }, config: { basePath: '/chat' }, user: { permissions: [] } } as unknown as IotaContext;
const message = (content: string) => ({ content, attachments: [] }) as unknown as QueuedMessage;

describe('MessageQueueList', () => {
  // Falsely green if the queue does not change between opening the field and saving it.
  it('saves an edit to its own message after the queue has moved up', () => {
    const [first, second] = [message('first'), message('second')];
    const [queue, setQueue] = createSignal([first, second]);
    const onUpdate = vi.fn();
    render(() => <IotaContextProvider context={context}><MessageQueueList queue={queue()} onRemove={() => {}} onUpdate={onUpdate}/></IotaContextProvider>);
    fireEvent.click(screen.getAllByRole('button', { name: /Edit/ })[1]);
    const field = screen.getByRole('textbox');
    fireEvent.input(field, { target: { value: 'second, edited' } });
    setQueue([second]);
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' });
    expect(onUpdate.mock.calls).toEqual([[0, 'second, edited']]);
  });
});
