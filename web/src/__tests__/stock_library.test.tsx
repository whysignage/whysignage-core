import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { StockLibrary } from '../components/StockLibrary';

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

it.each([true,false])('keeps selection explicit and attributes imports (easy %s)', async easy => {
  const save = vi.fn().mockResolvedValue(undefined);
  const searches:string[] = [];
  const files:string[] = [];
  vi.stubGlobal('fetch', async (path:string, init:RequestInit) => {
    if (path.endsWith('/providers')) return Response.json(['pexels','pixabay']);
    const body = JSON.parse(String(init.body));
    if (path.endsWith('/file')) {
      files.push(body.token);
      return new Response('fixture', {headers:{'Content-Type':'image/jpeg'}});
    }
    searches.push(body.provider);
    if(body.provider==='pixabay') return Response.json({error:'Unavailable'}, {status:503});
    return Response.json([{provider:'pexels', kind:'photo', id:'42', author:'Example',
      page:'https://www.pexels.com/photo/42', preview:'https://images.pexels.com/42.jpeg',
      width:900, height:600, token:'selected'}]);
  });
  render(<StockLibrary easy={easy} it={false} save={save}/>);
  fireEvent.click(await screen.findByRole('button',{name:'Browse'}));
  expect(screen.getAllByRole('combobox')).toHaveLength(easy?1:3);
  fireEvent.change(screen.getByRole('searchbox'),{target:{value:'coffee'}});
  fireEvent.click(screen.getByRole('button',{name:'Search'}));
  const select=await screen.findByRole('button',{name:/Import.*Example/});
  expect(searches.sort()).toEqual(['pexels','pixabay']);
  expect(files).toEqual([]);
  fireEvent.click(select);
  await waitFor(()=>expect(save).toHaveBeenCalledTimes(1));
  expect(files).toEqual(['selected']);
  expect(save.mock.calls[0][1]).toEqual(['pexels','pexels-42','Example']);
});
