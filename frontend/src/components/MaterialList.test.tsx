import { describe, expect, it } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { MaterialList } from './MaterialList';

describe('MaterialList', () => {
  it('показывает конкретные материалы и количество дефицита', () => {
    const html = renderToStaticMarkup(<MaterialList items={{ ONT: 2, CORD: 3 }} deficit />);
    expect(html).toContain('CORD');
    expect(html).toContain('−3');
    expect(html).toContain('ONT');
    expect(html).toContain('−2');
    expect(html.indexOf('CORD')).toBeLessThan(html.indexOf('ONT'));
  });

  it('обозначает отсутствие дефицита текстом', () => {
    expect(renderToStaticMarkup(<MaterialList items={{}} empty="Нет дефицита" />)).toContain('Нет дефицита');
  });
});
