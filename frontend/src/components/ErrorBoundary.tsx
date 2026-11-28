import { Component, type ErrorInfo, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { BUTTON, BUTTON_SECONDARY, CARD } from '../ui';

interface Props {
    children: ReactNode;
}

interface State {
    hasError: boolean;
    error: Error | null;
}

// Functional inner component to access useTranslation hook
function ErrorDisplay({ error, onTryAgain, onGoBack }: {
    error: Error | null;
    onTryAgain: () => void;
    onGoBack: () => void;
}) {
    const { t } = useTranslation();

    return (
        <div className="mx-auto mt-12 flex max-w-[480px] flex-col items-center p-6 text-center">
            <div className={`${CARD} w-full p-12`}>
                <div className="mb-6 text-5xl" aria-hidden="true">😵</div>
                <h1 className="mb-2 text-xl font-bold">
                    {t('errorBoundary.title', 'Oops! Something went wrong')}
                </h1>
                <p className="mb-6 text-muted">
                    {t('errorBoundary.description', "We're sorry, but an unexpected error occurred. You can try again, go back, or reload the page.")}
                </p>
                {error && (
                    <details className="mb-6 text-left">
                        <summary className="cursor-pointer text-sm text-muted">
                            {t('errorBoundary.showDetails', 'Show error details')}
                        </summary>
                        <div className="mt-2 max-h-32 overflow-y-auto rounded border-t border-line bg-hover p-4 font-mono text-sm break-words text-danger">
                            {error.toString()}
                        </div>
                    </details>
                )}
                <div className="flex w-full flex-col gap-2">
                    <button onClick={onTryAgain} className={`${BUTTON} w-full`}>
                        🔄 {t('errorBoundary.tryAgain', 'Try Again')}
                    </button>
                    <button onClick={onGoBack} className={`${BUTTON_SECONDARY} w-full`}>
                        ← {t('errorBoundary.goBack', 'Go Back')}
                    </button>
                    <button onClick={() => window.location.reload()} className={`${BUTTON_SECONDARY} w-full`}>
                        🔃 {t('errorBoundary.reloadPage', 'Reload Page')}
                    </button>
                </div>
            </div>
        </div>
    );
}

class ErrorBoundary extends Component<Props, State> {
    public state: State = {
        hasError: false,
        error: null
    };

    public static getDerivedStateFromError(error: Error): State {
        return { hasError: true, error };
    }

    public componentDidCatch(error: Error, errorInfo: ErrorInfo) {
        console.error('Uncaught error:', error, errorInfo);
    }

    private handleTryAgain = () => {
        this.setState({ hasError: false, error: null });
    };

    private handleGoBack = () => {
        this.setState({ hasError: false, error: null });
        window.history.back();
    };

    public render() {
        if (this.state.hasError) {
            return (
                <ErrorDisplay
                    error={this.state.error}
                    onTryAgain={this.handleTryAgain}
                    onGoBack={this.handleGoBack}
                />
            );
        }

        return this.props.children;
    }
}

export default ErrorBoundary;
