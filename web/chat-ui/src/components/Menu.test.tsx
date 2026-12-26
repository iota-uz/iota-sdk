import { cleanup, fireEvent, render, screen } from '@solidjs/testing-library';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Menu, MenuButton, MenuItem, MenuItems } from './Menu';

afterEach(cleanup);

describe('Menu', () => {
  it('opens one menu and runs its action once', () => {
    const run = vi.fn();
    render(() => <Menu><MenuButton>Open</MenuButton><MenuItems><MenuItem><button type="button" onClick={run}>Rename</button></MenuItem></MenuItems></Menu>);
    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    expect(screen.getAllByRole('menu', { hidden: true })).toHaveLength(1);
    fireEvent.click(screen.getByText('Rename'));
    expect(run).toHaveBeenCalledOnce();
    expect(screen.queryByRole('menu', { hidden: true })).toBeNull();
  });

  it('leaves the focus where the action put it', () => {
    let field!: HTMLInputElement;
    render(() => <><input ref={field}/><Menu><MenuButton>Open</MenuButton><MenuItems><MenuItem><button type="button" onClick={() => field.focus()}>Rename</button></MenuItem></MenuItems></Menu></>);
    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    fireEvent.click(screen.getByText('Rename'));
    expect(document.activeElement).toBe(field);
  });
});
