// Never persist ledger data. Only navigations get an offline fallback.
self.addEventListener('fetch', event => {
  const url = new URL(event.request.url)
  if (event.request.method !== 'GET' || event.request.mode !== 'navigate' ||
      url.origin !== self.location.origin || url.pathname.startsWith('/api') || url.pathname.startsWith('/mcp')) return
  event.respondWith(fetch(event.request).catch(() => new Response(
    '<!doctype html><meta name="viewport" content="width=device-width"><title>DDBY offline</title><body style="font:18px system-ui;padding:8%;background:#171620;color:white"><h1 style="color:#d1fb55">DDBY.</h1><p>Connect to your server to view your finances.</p><a style="color:white" href="/">Try again</a>',
    { headers: { 'Content-Type': 'text/html; charset=utf-8', 'Cache-Control': 'no-store' } },
  )))
})
