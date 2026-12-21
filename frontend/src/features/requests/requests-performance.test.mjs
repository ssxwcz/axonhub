import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const tableSource = readFileSync(new URL('./components/requests-table.tsx', import.meta.url), 'utf8');
const pageSource = readFileSync(new URL('./index.tsx', import.meta.url), 'utf8');
const columnsSource = readFileSync(new URL('./components/requests-columns.tsx', import.meta.url), 'utf8');

test('auto-refresh rows do not animate layout or row height', () => {
  assert.match(tableSource, /const RequestTableRow = memo\(/);
  assert.match(tableSource, /<AnimatePresence initial=\{false\}>/);
  assert.doesNotMatch(tableSource, /mode=['"]popLayout['"]/);
  assert.doesNotMatch(tableSource, /^\s+layout$/m);
  assert.doesNotMatch(tableSource, /height:\s*(?:0|'auto')/);
  assert.doesNotMatch(tableSource, /type:\s*'spring'/);
});

test('request rows and columns keep stable references between list updates', () => {
  assert.match(columnsSource, /const columns = useMemo<ColumnDef<Request>\[\]>/);
  assert.match(tableSource, /<RequestTableRow key=\{row\.id\} row=\{row\} \/>/);
  assert.match(pageSource, /const requests = useMemo\(/);
  assert.match(pageSource, /const whereClause = useMemo\(/);
});

test('server-side request filters do not calculate table facets', () => {
  assert.doesNotMatch(tableSource, /getFacetedRowModel/);
  assert.doesNotMatch(tableSource, /getFacetedUniqueValues/);
});

test('tooltips share the application provider instead of creating one per tooltip', () => {
  const tooltipSource = readFileSync(new URL('./../../components/ui/tooltip.tsx', import.meta.url), 'utf8');
  const mainSource = readFileSync(new URL('./../../main.tsx', import.meta.url), 'utf8');

  assert.match(mainSource, /<TooltipProvider>\s*<RouterProvider/);
  assert.doesNotMatch(tooltipSource, /function Tooltip\([\s\S]*?<TooltipProvider>/);
});
