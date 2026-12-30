import { type JSX, createSignal } from 'solid-js';
import { fireEvent, render, screen, waitFor } from '@solidjs/testing-library';
import { expect, it, vi } from 'vitest';
import { IotaContextProvider } from '../context/IotaContext';
import type { ChatDataSource } from '../types';
import type { IotaContext } from '../types/iota';
import { SessionMembersModal } from './SessionMembersModal';

vi.mock('@iota-uz/sdk/solid', () => ({ Portal: (props: { children: JSX.Element }) => <div>{props.children}</div> }));

const context = { user: { permissions: [] }, locale: { language: 'en', translations: {} }, config: {} } as unknown as IotaContext;
const user = (id: string, firstName: string) => ({ id, firstName, lastName: 'Lee', initials: firstName[0] });

it('an answer for the previous chat leaves the open form alone', async () => {
  let finishFirst = () => {};
  const dataSource = {
    listUsers: async () => [user('1', 'Ann'), user('2', 'Bob')],
    listSessionMembers: async () => [],
    addSessionMember: () => new Promise<void>((resolve) => { finishFirst = resolve; }),
    updateSessionMemberRole: async () => {},
    removeSessionMember: async () => {},
  } as unknown as ChatDataSource;
  const [chat, setChat] = createSignal('a');
  render(() => (
    <IotaContextProvider context={context}>
      <SessionMembersModal isOpen sessionId={chat()} dataSource={dataSource} onClose={() => {}}/>
    </IotaContextProvider>
  ));
  const search = () => screen.getByRole<HTMLInputElement>('combobox', { name: 'BiChat.Share.AddMember' });
  const add = () => screen.getByRole<HTMLButtonElement>('button', { name: 'BiChat.Share.Add' });
  const choose = async (name: string) => {
    fireEvent.click(search());
    fireEvent.mouseDown(await screen.findByRole('option', { name }));
  };

  await choose('Ann Lee');
  fireEvent.click(add());
  expect(search().disabled).toBe(true);

  setChat('b');
  expect(search().disabled).toBe(false);
  await choose('Bob Lee');
  finishFirst();

  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(search().value).toBe('Bob Lee');
  await waitFor(() => expect(add().disabled).toBe(false));
});
