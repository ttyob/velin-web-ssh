import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import ts from 'typescript';

const source = await readFile(new URL('../src/modifiedLines.ts', import.meta.url), 'utf8');
const output = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ES2022, target: ts.ScriptTarget.ES2022 } }).outputText;
const { modifiedLines } = await import('data:text/javascript;base64,' + Buffer.from(output).toString('base64'));

assert.deepEqual([...modifiedLines('a\nb\nc', 'a\nb\nc')], []);
assert.deepEqual([...modifiedLines('a\nb\nc', 'a\nB\nc')], [[2, 'modified']]);
assert.deepEqual([...modifiedLines('a\nb\nc', 'a\nx\nb\nc')], [[2, 'added']]);
assert.deepEqual([...modifiedLines('a\nb\nc', 'a\nb')], []);
assert.deepEqual([...modifiedLines('a\r\nb\r\n', 'a\r\nB\r\n')], [[2, 'modified']]);
console.log('modified line checks passed');
