self.addEventListener('install', event => event.waitUntil(self.skipWaiting()));

const scanID = /^[a-f0-9]{32}$/;

self.addEventListener('push', event => {
  let data;
  try { data = event.data?.json(); } catch { return; }
  const test = data?.kind === 'test';
  const research = data?.kind === 'wind' && scanID.test(data.scan) &&
    Number.isInteger(data.count) && data.count > 0 &&
    Number.isInteger(data.expires_at) && data.expires_at * 1000 > Date.now();
  if (!test && !research) return;

  event.waitUntil(self.registration.showNotification(test ? '小家 · 投资提醒测试' : '小家 · 新投资研究建议', {
    body: test ? '已收到浏览器投资研究测试通知。' : `${data.count} 只标的有新的模拟入场复核，点击查看依据和有效期。`,
    tag: test ? 'tinynest-investment-test' : `tinynest-investment-${data.scan}`,
    icon: '/icons/icon-192.png',
    data: research ? { scan: data.scan } : {},
  }));
});

self.addEventListener('notificationclick', event => {
  event.notification.close();
  const scan = event.notification.data?.scan;
  const target = new URL(scanID.test(scan) ? `/api/v1/investment-alerts/review?scan=${scan}` : '/assets?reminder=stocks', self.location.origin);
  event.waitUntil((async () => {
    const tabs = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
    const existing = tabs.find(tab => tab.url === target.href);
    return existing ? existing.focus() : self.clients.openWindow(target.href);
  })());
});
