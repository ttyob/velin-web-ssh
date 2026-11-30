import { snippetCompletion, type Completion, type CompletionContext, type CompletionResult } from '@codemirror/autocomplete';
import type { CodeLanguageId } from './codeLanguageDetection';
import type { CodeSymbol } from './codeOutline';

const snippets: Partial<Record<CodeLanguageId, Array<{ label: string; detail: string; template: string }>>> = {
  typescript: [
    { label: 'function', detail: '函数', template: 'function ${name}(${params}) {\n\t${}\n}' },
    { label: 'interface', detail: '接口', template: 'interface ${Name} {\n\t${}\n}' },
    { label: 'try-catch', detail: '异常处理', template: 'try {\n\t${}\n} catch (error) {\n\tconsole.error(error)\n}' },
  ],
  javascript: [
    { label: 'function', detail: '函数', template: 'function ${name}(${params}) {\n\t${}\n}' },
    { label: 'for-of', detail: '遍历', template: 'for (const ${item} of ${items}) {\n\t${}\n}' },
    { label: 'try-catch', detail: '异常处理', template: 'try {\n\t${}\n} catch (error) {\n\tconsole.error(error)\n}' },
  ],
  php: [
    { label: 'function', detail: '函数', template: 'function ${name}(${params}) {\n\t${}\n}' },
    { label: 'foreach', detail: '遍历', template: 'foreach (${items} as ${key} => ${value}) {\n\t${}\n}' },
    { label: 'try-catch', detail: '异常处理', template: 'try {\n\t${}\n} catch (\\Throwable $error) {\n\t${}\n}' },
  ],
  go: [
    { label: 'func', detail: '函数', template: 'func ${name}(${params}) ${}\n' },
    { label: 'iferr', detail: '错误处理', template: 'if err != nil {\n\treturn ${}\n}' },
  ],
  python: [
    { label: 'def', detail: '函数', template: 'def ${name}(${params}):\n\t${}' },
    { label: 'try-except', detail: '异常处理', template: 'try:\n\t${}\nexcept Exception as error:\n\t${}' },
  ],
};

function symbolCompletion(symbol: CodeSymbol): Completion {
  return { label: symbol.name, type: symbol.kind === 'class' || (symbol.kind as string) === 'interface' ? 'class' : 'variable', detail: symbol.kind };
}

export function editorCompletionSource(language: CodeLanguageId, symbols: CodeSymbol[] = []) {
  return (context: CompletionContext): CompletionResult | null => {
    const word = context.matchBefore(/[\w$@:-]*/);
    if (!word || (word.from === word.to && !context.explicit)) return null;
    const prefix = word.text.toLowerCase();
    const options: Completion[] = [];
    for (const item of snippets[language] || []) {
      if (prefix && !item.label.startsWith(prefix)) continue;
      options.push(snippetCompletion(item.template, { label: item.label, detail: item.detail, type: 'keyword' }));
    }
    for (const symbol of symbols) {
      if (prefix && !symbol.name.toLowerCase().startsWith(prefix)) continue;
      options.push(symbolCompletion(symbol));
    }
    return options.length ? { from: word.from, options, validFor: /^[\w$@:-]*$/ } : null;
  };
}
