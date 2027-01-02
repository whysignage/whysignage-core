import { expect, it, vi } from 'vitest';
import { render, fireEvent } from '@testing-library/react';
import { AppLibrary } from './AppLibrary';

it('recognizes a public link locally and preserves the draft and pro settings across mode changes', () => {
  const props = {lang:'it',onNotify:vi.fn(),onAsset:vi.fn(),onWeb:vi.fn(),onRefresh:async()=>{}};
  const {container,rerender} = render(<AppLibrary {...props} uiMode="pro"/>);
  const input = container.querySelector<HTMLInputElement>('input[type=url]')!;
  const duration = container.querySelectorAll<HTMLInputElement>('input[type=number]')[1];
  fireEvent.change(duration, {target:{value:'45'}});
  rerender(<AppLibrary {...props} uiMode="easy"/>);
  const url = 'https://www.youtube.com/watch?v=DemoVideo01';
  fireEvent.change(input, {target:{value:url}});
  expect(container.querySelector('select')?.value).toBe('youtube');
  expect(container.textContent).toContain('YouTube · 30 s');
  expect(duration.closest('[hidden]')).toBeTruthy();
  expect(container.querySelector('output')).toBeNull();
  rerender(<AppLibrary {...props} uiMode="pro"/>);
  expect(input.value).toBe(url);
  expect(duration.value).toBe('45');
  expect(container.querySelector('output')?.textContent).toContain('DemoVideo01');
  expect(props.onWeb).not.toHaveBeenCalled();
});
