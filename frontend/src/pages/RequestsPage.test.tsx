import { describe, expect, it } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import demo from '../../public/demo.json';
import { MockApi } from '../api/mock';
import { importState } from '../mocks/engine';
import { parseImport } from '../mocks/validation';
import { RequestsPage } from './RequestsPage';

describe('RequestsPage', () => {
  it('отображает ожидающую заявку и свободные остатки из снимка', () => {
    const html = renderToStaticMarkup(<RequestsPage api={new MockApi()} state={importState(parseImport(JSON.stringify(demo)))} setState={() => {}} loading={false} setLoading={() => {}} reload={() => {}} mode="mock" />);
    expect(html).toContain('R102');
    expect(html).toContain('Ожидает');
    expect(html).toContain('−2');
    expect(html).toContain('Свободные остатки');
    expect(html).toContain('СИМУЛЯЦИЯ');
  });
});
