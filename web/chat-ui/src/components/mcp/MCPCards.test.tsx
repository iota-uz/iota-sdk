import { cleanup, fireEvent, render, screen, waitFor } from '@solidjs/testing-library';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MCPApprovalCard, MCPUndoBanner } from './index';
import { mcpSafeHref } from './shared';

afterEach(cleanup);

function server(routes: Record<string, { status?: number; body: unknown }>) {
  const calls: { url: string; body: unknown }[] = [];
  const fetch = vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    const r = routes[url];
    return new Response(JSON.stringify(r?.body ?? { error: 'no route' }), { status: r ? (r.status ?? 200) : 404 });
  });
  return { fetch, calls };
}

const plan = { id: 'p1', plan_hash: 'h1', title: 'Create 12 invoices', client_name: 'Claude Code', change_count: 12, policy_reasons: ['More than 10 records'] };

describe('MCPApprovalCard', () => {
  it('approves with the remembered grant and turns into the undo banner', async () => {
    const s = server({
      '/mcp-ui/api/plans/p1/approve': { body: { status: 'applied', operation_id: 'op1', receipt: { operation_id: 'op1', links: [{ label: 'Invoices', href: '/finance/invoices' }, { label: 'Bad', href: 'javascript:alert(1)' }] } } },
      '/mcp-ui/api/operations/op1/undo': { body: { status: 'undone', undo_operation_id: 'op2' } },
    });
    const onApproved = vi.fn();
    render(() => <MCPApprovalCard plan={plan} fetch={s.fetch} onApproved={onApproved} />);
    expect(screen.getByText(/More than 10 records/)).toBeTruthy();
    expect(screen.getByRole('link', { name: /Review full plan/ }).getAttribute('href')).toBe('/mcp/plans/p1');
    fireEvent.click(screen.getByLabelText('Remember for 24 h'));
    fireEvent.click(screen.getByRole('button', { name: 'Approve & apply' }));
    expect(await screen.findByText('✦ Applied')).toBeTruthy();
    expect(s.calls[0]!.body).toEqual({ plan_hash: 'h1', remember_grant: { ttl_hours: 24 } });
    expect(onApproved).toHaveBeenCalledWith(expect.objectContaining({ operation_id: 'op1' }));
    expect(screen.getByRole('link', { name: /Invoices/ }).getAttribute('href')).toBe('/finance/invoices');
    expect(document.querySelector('a[href^="javascript"]')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: /Undo/ }));
    expect(await screen.findByText('Undone')).toBeTruthy();
    expect(s.calls[1]!.url).toBe('/mcp-ui/api/operations/op1/undo');
  });

  it('rejects with a note, in Russian', async () => {
    const s = server({ '/x/api/plans/p1/reject': { body: { status: 'rejected' } } });
    render(() => <MCPApprovalCard plan={plan} basePath="/x" lang="ru" fetch={s.fetch} />);
    fireEvent.click(screen.getByRole('button', { name: 'Отклонить' }));
    fireEvent.input(screen.getByLabelText('Заметка для агента (необязательно)'), { target: { value: 'Не тот месяц' } });
    fireEvent.click(screen.getByRole('button', { name: 'Отправить' }));
    expect(await screen.findByText('Отклонено')).toBeTruthy();
    expect(s.calls[0]!.body).toEqual({ note: 'Не тот месяц' });
  });

  it('explains a stale plan', async () => {
    const s = server({ '/mcp-ui/api/plans/p1/approve': { status: 409, body: { error: 'hash mismatch' } } });
    render(() => <MCPApprovalCard plan={plan} fetch={s.fetch} />);
    fireEvent.click(screen.getByRole('button', { name: 'Approve & apply' }));
    expect(await screen.findByText(/The plan changed/)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Approve & apply' })).toBeTruthy();
  });
});

describe('MCPUndoBanner', () => {
  it('reports a failed undo and stays undoable', async () => {
    const s = server({ '/mcp-ui/api/operations/o1/undo': { status: 409, body: { error: 'record changed since' } } });
    render(() => <MCPUndoBanner operationId="o1" summary="Updated client" fetch={s.fetch} />);
    fireEvent.click(screen.getByRole('button', { name: /Undo/ }));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('record changed since'));
    expect(screen.getByRole('button', { name: /Undo/ })).toBeTruthy();
  });

  it('hides undo when the operation cannot be reversed', () => {
    render(() => <MCPUndoBanner operationId="o1" summary="Sent email" undoable={false} />);
    expect(screen.queryByRole('button')).toBeNull();
  });
});

describe('mcpSafeHref', () => {
  it('keeps only same-origin paths and http(s) URLs', () => {
    expect(mcpSafeHref('/a')).toBe('/a');
    expect(mcpSafeHref('https://x.example/a')).toBe('https://x.example/a');
    expect(mcpSafeHref('//evil.example')).toBeUndefined();
    expect(mcpSafeHref('javascript:alert(1)')).toBeUndefined();
  });
});
