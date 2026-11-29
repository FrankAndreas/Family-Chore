import React, { useEffect, useRef } from 'react';
// A dialog in the family look (themes 2026-11-28): the page colour, nearly solid and blurred behind, so nothing of the
// page shows through its text
const SIZES = { small: 'max-w-[400px]', medium: 'max-w-[700px]', large: 'max-w-[1000px]' };

// Focus back to the dialog's opener. When the confirm removes it a moment later (a deleted reward, a claimed task, once
// the list reloads), to the page's main region: otherwise the keyboard starts again at the top of the page
function restoreFocus(opener: HTMLElement | null) {
    const toMain = () => document.querySelector<HTMLElement>('main')?.focus();
    if (!opener?.isConnected) {
        toMain();
        return;
    }
    opener.focus();
    const observer = new MutationObserver(() => {
        if (opener.isConnected) return;
        observer.disconnect();
        if (!document.activeElement || document.activeElement === document.body) toMain();
    });
    observer.observe(document.body, { childList: true, subtree: true });
    setTimeout(() => observer.disconnect(), 5000);
}

interface ModalProps {
    isOpen: boolean;
    onClose: () => void;
    title: string;
    children: React.ReactNode;
    size?: 'small' | 'medium' | 'large';
}

const Modal: React.FC<ModalProps> = ({
    isOpen,
    onClose,
    title,
    children,
    size = 'medium'
}) => {
    const modalRef = useRef<HTMLDivElement>(null);
    const previousFocusRef = useRef<HTMLElement | null>(null);

    useEffect(() => {
        if (isOpen) {
            previousFocusRef.current = document.activeElement as HTMLElement;

            // Wait for render before trying to focus
            requestAnimationFrame(() => {
                const focusableElements = modalRef.current?.querySelectorAll(
                    'button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])'
                );
                if (focusableElements && focusableElements.length > 0) {
                    (focusableElements[0] as HTMLElement).focus();
                } else if (modalRef.current) {
                    modalRef.current.focus();
                }
            });
            // On close, and on unmount while open (a dialog rendered only while needed): focus back to the opener
            return () => restoreFocus(previousFocusRef.current);
        }
    }, [isOpen]);

    useEffect(() => {
        const handleKeyDown = (e: KeyboardEvent) => {
            if (!isOpen) return;

            if (e.key === 'Escape') {
                onClose();
                return;
            }

            if (e.key === 'Tab') {
                const focusableElements = modalRef.current?.querySelectorAll(
                    'button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])'
                );

                if (!focusableElements || focusableElements.length === 0) {
                    e.preventDefault();
                    return;
                }

                const firstElement = focusableElements[0] as HTMLElement;
                const lastElement = focusableElements[focusableElements.length - 1] as HTMLElement;

                if (e.shiftKey) {
                    if (document.activeElement === firstElement || document.activeElement === modalRef.current) {
                        lastElement.focus();
                        e.preventDefault();
                    }
                } else {
                    if (document.activeElement === lastElement) {
                        firstElement.focus();
                        e.preventDefault();
                    }
                }
            }
        };

        document.addEventListener('keydown', handleKeyDown);
        return () => document.removeEventListener('keydown', handleKeyDown);
    }, [isOpen, onClose]);

    if (!isOpen) return null;

    return (
        <div className="fixed inset-0 z-[9998] flex animate-[modal-fade-in_0.2s_ease-out] items-center justify-center bg-page/70 p-5 backdrop-blur-sm max-md:p-2.5" onClick={onClose}>
            <div
                ref={modalRef}
                className={`max-h-[90vh] w-full animate-[modal-slide-up_0.3s_ease-out] overflow-y-auto rounded-[20px] border border-line bg-page/95 text-ink shadow-card backdrop-blur-glass max-md:max-h-[95vh] ${SIZES[size]}`}
                onClick={(e) => e.stopPropagation()}
                role="dialog"
                aria-modal="true"
                aria-labelledby="modal-title"
                tabIndex={-1}
            >
                <div className="flex items-center justify-between border-b border-line px-[30px] py-6 max-md:p-5">
                    <h2 id="modal-title" className="m-0 text-2xl font-bold text-ink max-md:text-xl">{title}</h2>
                    <button
                        className="flex h-8 w-8 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-2xl text-muted transition hover:rotate-90 hover:bg-hover hover:text-ink"
                        onClick={onClose}
                        aria-label="Close modal"
                    >
                        ✕
                    </button>
                </div>
                <div className="p-[30px] max-md:p-5">
                    {children}
                </div>
            </div>
        </div>
    );
};

export default Modal;
