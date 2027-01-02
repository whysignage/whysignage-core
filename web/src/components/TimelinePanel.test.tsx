import { render, fireEvent, cleanup, waitFor } from '@testing-library/react';
import { it, expect, afterEach } from 'vitest';
import { TimelinePanel } from './TimelinePanel';
afterEach(() => { cleanup(); localStorage.clear(); });

it('starts closed, remembers each optional timeline separately and allows closing again', async () => {
  const panel = <TimelinePanel view="playlist" className=""><summary>Timeline</summary>Example</TimelinePanel>;
  const first = render(panel);
  expect(first.container.querySelector('details')?.open).toBe(false);
  fireEvent.click(first.getByText('Timeline'));
  await waitFor(() => expect(localStorage.getItem('whysignage.timeline.playlist')).toBe('1'));
  first.unmount();
  const next = render(<>{panel}<TimelinePanel view="zones" className=""><summary>Zones</summary></TimelinePanel></>);
  expect(next.container.querySelector('details')?.open).toBe(true);
  expect(next.container.querySelectorAll('details')[1].open).toBe(false);
  fireEvent.click(next.getByText('Timeline'));
  await waitFor(() => expect(localStorage.getItem('whysignage.timeline.playlist')).toBe('0'));
});
