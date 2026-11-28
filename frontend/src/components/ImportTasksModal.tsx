import React, { useState, useRef } from 'react';
import Modal from './Modal';
import { BUTTON, BUTTON_SECONDARY, ERROR_BOX, FIELD_BASE, ICON_BUTTON } from '../ui';

// A schema or example: code on the field colour, scrolling inside its box
const PRE = 'm-0 h-[200px] overflow-x-auto rounded-md border border-line bg-field p-3 text-xs text-ink';
import type { TaskImportItem, ImportResult } from '../api';
import { importTasks } from '../api';
import { useToast } from '../context/ToastContext';

interface ImportTasksModalProps {
    isOpen: boolean;
    onClose: () => void;
    onSuccess: () => void;
}

const ImportTasksModal: React.FC<ImportTasksModalProps> = ({
    isOpen,
    onClose,
    onSuccess
}) => {
    const [jsonInput, setJsonInput] = useState('');
    const [parsedTasks, setParsedTasks] = useState<TaskImportItem[]>([]);
    const [parseError, setParseError] = useState<string | null>(null);
    const [skipDuplicates, setSkipDuplicates] = useState(false);
    const [isImporting, setIsImporting] = useState(false);
    const [importResult, setImportResult] = useState<ImportResult | null>(null);
    const fileInputRef = useRef<HTMLInputElement>(null);
    const { showToast } = useToast();

    const handleJsonChange = (text: string) => {
        setJsonInput(text);
        setParseError(null);
        setParsedTasks([]);
        setImportResult(null);

        if (!text.trim()) return;

        try {
            const parsed = JSON.parse(text);
            // Support both {tasks: [...]} and [...] formats
            const tasks = Array.isArray(parsed) ? parsed : parsed.tasks;
            if (!Array.isArray(tasks)) {
                throw new Error('Expected an array of tasks or object with "tasks" array');
            }
            setParsedTasks(tasks);
        } catch (e) {
            setParseError(e instanceof Error ? e.message : 'Invalid JSON');
        }
    };

    const handleFileUpload = (e: React.ChangeEvent<HTMLInputElement>) => {
        const file = e.target.files?.[0];
        if (!file) return;

        const reader = new FileReader();
        reader.onload = (event) => {
            const text = event.target?.result as string;
            handleJsonChange(text);
        };
        reader.readAsText(file);
    };

    const handleImport = async () => {
        if (parsedTasks.length === 0) return;

        setIsImporting(true);
        try {
            const response = await importTasks({
                tasks: parsedTasks,
                skip_duplicates: skipDuplicates
            });
            setImportResult(response.data);
            if (response.data.success && response.data.created.length > 0) {
                showToast(`Successfully imported ${response.data.created.length} tasks!`, 'success');
                onSuccess();
            } else if (response.data.success && response.data.created.length === 0) {
                showToast('No new tasks were imported (duplicates skipped).', 'info');
            } else {
                showToast('Import completed with some issues.', 'warning');
            }
        } catch (e: any) { // eslint-disable-line @typescript-eslint/no-explicit-any
            // Extract detailed error from FastAPI 422 response
            let errorMessage = 'Import failed';

            if (e.response && e.response.data && e.response.data.detail) {
                const detail = e.response.data.detail;
                if (Array.isArray(detail)) {
                    // FastAPI validation error array
                    errorMessage = detail.map((err: any) => // eslint-disable-line @typescript-eslint/no-explicit-any
                        `${err.loc.join('.')} - ${err.msg}`
                    ).join('\n');
                } else {
                    errorMessage = detail.toString();
                }
            } else if (e instanceof Error) {
                errorMessage = e.message;
            }

            setParseError(errorMessage);
            showToast('Failed to import tasks', 'error');
        } finally {
            setIsImporting(false);
        }
    };

    const [showSchema, setShowSchema] = useState(false);

    const handleClose = () => {
        setJsonInput('');
        setParsedTasks([]);
        setParseError(null);
        setImportResult(null);
        setSkipDuplicates(false);
        setShowSchema(false);
        onClose();
    };

    const taskSchema = `{
  "name": "string",
  "description": "string",
  "base_points": "number",
  "assigned_role": "string (optional, e.g. 'Partner', 'Child')",
  "schedule_type": "string (e.g. 'daily')",
  "default_due_time": "string (HH:MM)",
  "recurrence_min_days": "number (optional)",
  "recurrence_max_days": "number (optional)",
  "requires_photo_verification": "boolean (optional)"
}`;

    const sampleJson = `{
  "tasks": [
    {
      "name": "Breakfast Prep",
      "description": "Help prepare breakfast",
      "base_points": 5,
      "assigned_role": "Child",
      "schedule_type": "daily",
      "default_due_time": "07:30",
      "requires_photo_verification": false
    }
  ]
}`;

    const copyToClipboard = (text: string) => {
        navigator.clipboard.writeText(text);
        showToast('Copied to clipboard!', 'success');
    };

    return (
        <Modal isOpen={isOpen} onClose={handleClose} title="Import Tasks" size="large">
            <div className="flex flex-col gap-4">
                <p className="m-0 text-muted">
                    Paste task JSON below or upload a file. You can export existing tasks to see the format.
                </p>

                <div className="flex flex-wrap gap-2">
                    <input
                        type="file"
                        accept=".json"
                        ref={fileInputRef}
                        onChange={handleFileUpload}
                        className="hidden"
                    />
                    <button
                        type="button"
                        className={BUTTON_SECONDARY}
                        onClick={() => fileInputRef.current?.click()}
                    >
                        📁 Upload File
                    </button>
                    <button
                        type="button"
                        className={BUTTON_SECONDARY}
                        onClick={() => handleJsonChange(sampleJson)}
                    >
                        📝 Load Example
                    </button>
                    <button
                        type="button"
                        className={BUTTON_SECONDARY}
                        onClick={() => setShowSchema(!showSchema)}
                    >
                        {showSchema ? '🔽 Hide Schema' : 'ℹ️ Show Schema'}
                    </button>
                </div>

                {showSchema && (
                    <div className="mb-2 grid grid-cols-2 gap-4 rounded-control border border-line bg-surface p-4 max-md:grid-cols-1">
                        <div className="flex flex-col">
                            <div className="mb-2 flex items-center justify-between">
                                <h5 className="m-0 font-semibold text-ink">Task Object Schema</h5>
                                <button
                                    className={ICON_BUTTON}
                                    onClick={() => copyToClipboard(taskSchema)}
                                    title="Copy Schema"
                                >
                                    📋
                                </button>
                            </div>
                            <pre className={PRE}>{taskSchema}</pre>
                        </div>
                        <div className="flex flex-col">
                            <div className="mb-2 flex items-center justify-between">
                                <h5 className="m-0 font-semibold text-ink">Example JSON</h5>
                                <button
                                    className={ICON_BUTTON}
                                    onClick={() => copyToClipboard(sampleJson)}
                                    title="Copy Example"
                                >
                                    📋
                                </button>
                            </div>
                            <pre className={PRE}>{sampleJson}</pre>
                        </div>
                    </div>
                )}

                <textarea
                    aria-label="Task JSON"
                    className={`${FIELD_BASE} w-full resize-y p-3 font-mono text-sm`}
                    placeholder="Paste JSON here..."
                    value={jsonInput}
                    onChange={(e) => handleJsonChange(e.target.value)}
                    rows={12}
                />

                {parseError && (
                    <div role="alert" className={`${ERROR_BOX} whitespace-pre-wrap`}>
                        ⚠️ {parseError}
                    </div>
                )}

                {parsedTasks.length > 0 && !importResult && (
                    <div className="rounded-control border border-line bg-surface p-4">
                        <h4 className="mb-2 font-semibold text-ink">Preview: {parsedTasks.length} task(s) to import</h4>
                        <ul className="m-0 list-disc pl-6 text-muted [&_li]:mb-1 [&_strong]:text-ink">
                            {parsedTasks.slice(0, 5).map((task, i) => (
                                <li key={i}>
                                    <strong>{task.name}</strong> — {task.base_points} pts
                                    {task.assigned_role && ` (${task.assigned_role})`}
                                </li>
                            ))}
                            {parsedTasks.length > 5 && (
                                <li className="italic">...and {parsedTasks.length - 5} more</li>
                            )}
                        </ul>

                        <label className="mt-3 flex cursor-pointer items-center gap-2 text-muted">
                            <input
                                type="checkbox"
                                checked={skipDuplicates}
                                onChange={(e) => setSkipDuplicates(e.target.checked)}
                            />
                            Skip tasks with duplicate names
                        </label>
                    </div>
                )}

                {importResult && (
                    <div className={`rounded-control border p-4 text-ink [&_details]:mt-2 [&_summary]:cursor-pointer [&_summary]:font-medium [&_ul]:mt-1 [&_ul]:max-h-[100px] [&_ul]:list-disc [&_ul]:overflow-y-auto [&_ul]:pl-6 ${importResult.success ? 'border-success/40 bg-success/10' : 'border-warning/40 bg-warning/10'}`}>
                        <h4 className="mb-2 font-semibold">{importResult.success ? '✅ Import Complete' : '⚠️ Import Complete with Issues'}</h4>
                        <p>{importResult.summary}</p>
                        {importResult.created.length > 0 && (
                            <details>
                                <summary>Created ({importResult.created.length})</summary>
                                <ul>{importResult.created.map((n, i) => <li key={i}>{n}</li>)}</ul>
                            </details>
                        )}
                        {importResult.skipped.length > 0 && (
                            <details>
                                <summary>Skipped ({importResult.skipped.length})</summary>
                                <ul>{importResult.skipped.map((n, i) => <li key={i}>{n}</li>)}</ul>
                            </details>
                        )}
                        {importResult.errors.length > 0 && (
                            <details open>
                                <summary>Errors ({importResult.errors.length})</summary>
                                <ul className="text-danger">{importResult.errors.map((e, i) => <li key={i}>{e}</li>)}</ul>
                            </details>
                        )}
                    </div>
                )}

                <div className="mt-2 flex justify-end gap-3">
                    <button type="button" className={BUTTON_SECONDARY} onClick={handleClose}>
                        {importResult ? 'Close' : 'Cancel'}
                    </button>
                    {!importResult && (
                        <button
                            type="button"
                            className={BUTTON}
                            onClick={handleImport}
                            disabled={parsedTasks.length === 0 || isImporting}
                        >
                            {isImporting ? 'Importing...' : `Import ${parsedTasks.length} Task(s)`}
                        </button>
                    )}
                </div>
            </div>

        </Modal>
    );
};

export default ImportTasksModal;
