export function callHandler<TEvent>(handler: unknown, event: TEvent): void {
  if (typeof handler === 'function') {
    handler(event)
  } else if (Array.isArray(handler) && typeof handler[0] === 'function') {
    handler[0](handler[1], event)
  }
}

