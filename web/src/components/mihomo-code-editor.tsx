import { useEffect, useRef } from "react";
import * as monaco from "monaco-editor/editor";
import "monaco-editor/editor/browser/coreCommands";
import "monaco-editor/editor/contrib/bracketMatching/browser/bracketMatching";
import "monaco-editor/editor/contrib/comment/browser/comment";
import "monaco-editor/editor/contrib/contextmenu/browser/contextmenu";
import "monaco-editor/editor/contrib/find/browser/findController";
import "monaco-editor/editor/contrib/folding/browser/folding";
import "monaco-editor/editor/contrib/format/browser/formatActions";
import "monaco-editor/editor/contrib/hover/browser/hoverContribution";
import "monaco-editor/editor/contrib/indentation/browser/indentation";
import "monaco-editor/editor/contrib/multicursor/browser/multicursor";
import "monaco-editor/editor/contrib/suggest/browser/suggestController";
import "monaco-editor/editor/contrib/wordHighlighter/browser/wordHighlighter";
import "monaco-editor/languages/definitions/javascript/register";
import "monaco-editor/languages/definitions/yaml/register";
import { javascriptDefaults } from "monaco-editor/languages/features/typescript/register";
import EditorWorker from "monaco-editor/editor/editor.worker?worker";
import TSWorker from "monaco-editor/language/typescript/ts.worker?worker";
import { configureMonacoYaml, type JSONSchema } from "monaco-yaml";
import mihomoSchema from "meta-json-schema/schemas/meta-json-schema.json";
import { useIsDarkMode } from "./chart/use-color-mode";
import YAMLWorker from "./mihomo-yaml.worker?worker";

type RewriteKind = "yaml" | "javascript";

let monacoConfigured = false;

function ensureMonacoConfigured() {
  if (monacoConfigured) return;
  monacoConfigured = true;

  const environment = globalThis as typeof globalThis & {
    MonacoEnvironment?: { getWorker: (_moduleId: string, label: string) => Worker };
  };

  environment.MonacoEnvironment = {
    getWorker: (_moduleId, label) => {
      if (label === "yaml") return new YAMLWorker();
      if (label === "javascript" || label === "typescript") return new TSWorker();
      return new EditorWorker();
    }
  };

  const clashPartySchema = {
    ...mihomoSchema,
    title: "Mihomo config rewrite (Clash Party semantics)",
    patternProperties: {
      "^\\+.+$": { description: "Prepend to an array (Clash Party +key syntax)" },
      ".+\\+$": { description: "Append to an array (Clash Party key+ syntax)" },
      ".+!$": { description: "Force-replace a value (Clash Party key! syntax)" }
    }
  };

  // monaco-yaml@5.5 still calls the pre-0.56 createWebWorker({ label, createData })
  // signature; adapt it to monaco-editor@0.56's { worker } descriptor.
  const monacoForYaml = {
    ...monaco,
    editor: {
      ...monaco.editor,
      createWebWorker: <T extends object>(opts: {
        createData?: unknown;
        host?: monaco.editor.IInternalWebWorkerOptions["host"];
        keepIdleModels?: boolean;
      }) => {
        const worker = new YAMLWorker();
        worker.postMessage("ignore");
        worker.postMessage(opts.createData);
        return monaco.editor.createWebWorker<T>({
          worker: Promise.resolve(worker),
          host: opts.host,
          keepIdleModels: opts.keepIdleModels
        });
      }
    }
  };

  configureMonacoYaml(monacoForYaml as unknown as typeof monaco, {
    enableSchemaRequest: false,
    validate: true,
    format: { enable: true },
    hover: true,
    completion: true,
    yamlVersion: "1.2",
    schemas: [
      {
        uri: "boxfleet://schemas/mihomo-rewrite.json",
        fileMatch: ["**/*.boxfleet-rewrite.yaml"],
        schema: clashPartySchema as unknown as JSONSchema
      }
    ]
  });

  javascriptDefaults.addExtraLib(
    `type MihomoProxy = Record<string, unknown> & { name: string; type: string };
interface MihomoConfig {
  proxies?: MihomoProxy[];
  "proxy-groups"?: Array<Record<string, unknown> & { name: string; type: string }>;
  rules?: string[];
  [key: string]: unknown;
}
/** Return the rewritten config synchronously. Node APIs and async results are unavailable. */
declare function main(config: MihomoConfig): MihomoConfig;`,
    "boxfleet://types/mihomo-rewrite.d.ts"
  );
}

const editorOptions: monaco.editor.IStandaloneEditorConstructionOptions = {
  automaticLayout: true,
  minimap: { enabled: false },
  fontSize: 13,
  lineHeight: 20,
  scrollBeyondLastLine: false,
  wordWrap: "on",
  padding: { top: 12 }
};

export function MihomoCodeEditor({
  value,
  kind,
  readOnly = false,
  onChange
}: {
  value: string;
  kind: RewriteKind;
  readOnly?: boolean;
  onChange?: (value: string) => void;
}) {
  const hostRef = useRef<HTMLDivElement>(null);
  const editorRef = useRef<monaco.editor.IStandaloneCodeEditor | null>(null);
  const changeRef = useRef(onChange);
  const valueRef = useRef(value);
  const isDarkMode = useIsDarkMode();

  useEffect(() => {
    changeRef.current = onChange;
    valueRef.current = value;
  }, [onChange, value]);

  useEffect(() => {
    monaco.editor.setTheme(isDarkMode ? "vs-dark" : "vs");
  }, [isDarkMode]);

  useEffect(() => {
    if (!hostRef.current) return;
    ensureMonacoConfigured();
    const uri = monaco.Uri.parse(
      kind === "yaml" ? `file:///rewrite-${crypto.randomUUID()}.boxfleet-rewrite.yaml` : `file:///rewrite-${crypto.randomUUID()}.js`
    );
    const model = monaco.editor.createModel(valueRef.current, kind === "yaml" ? "yaml" : "javascript", uri);
    const editor = monaco.editor.create(hostRef.current, { ...editorOptions, model, readOnly });
    editorRef.current = editor;
    const subscription = editor.onDidChangeModelContent(() => changeRef.current?.(editor.getValue()));
    return () => {
      subscription.dispose();
      editor.dispose();
      model.dispose();
      editorRef.current = null;
    };
  }, [kind, readOnly]);

  useEffect(() => {
    const editor = editorRef.current;
    if (editor && editor.getValue() !== value) editor.setValue(value);
  }, [value]);

  return <div ref={hostRef} className="h-[34rem] overflow-hidden rounded-lg border border-kumo-line" />;
}
