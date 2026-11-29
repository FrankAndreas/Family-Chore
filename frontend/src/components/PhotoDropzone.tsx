import React, { useState, useEffect, useCallback } from 'react';
import { useTranslation } from 'react-i18next';

interface PhotoDropzoneProps {
    instanceId: number;
    photo: File | null;
    onPhotoChange: (instanceId: number, file: File | null) => void;
}

// Helper component to manage Object URL lifecycle
const PhotoPreview: React.FC<{ file: File }> = ({ file }) => {
    const [url, setUrl] = useState<string>('');

    useEffect(() => {
        const objectUrl = URL.createObjectURL(file);
        // eslint-disable-next-line react-hooks/set-state-in-effect
        setUrl(objectUrl);
        return () => URL.revokeObjectURL(objectUrl);
    }, [file]);

    return (
        <img
            src={url}
            alt="Task completion verification photo"
            className="h-auto w-full rounded border border-line object-cover"
        />
    );
};

const PhotoDropzone: React.FC<PhotoDropzoneProps> = ({ instanceId, photo, onPhotoChange }) => {
    const { t } = useTranslation();

    const handleDragOver = useCallback((e: React.DragEvent<HTMLLabelElement>) => {
        e.preventDefault();
        e.currentTarget.classList.add('drag-active');
    }, []);

    const handleDragLeave = useCallback((e: React.DragEvent<HTMLLabelElement>) => {
        e.preventDefault();
        e.currentTarget.classList.remove('drag-active');
    }, []);

    const handleDrop = useCallback((e: React.DragEvent<HTMLLabelElement>) => {
        e.preventDefault();
        e.currentTarget.classList.remove('drag-active');
        const file = e.dataTransfer.files ? e.dataTransfer.files[0] : null;
        if (file && file.type.startsWith('image/')) {
            onPhotoChange(instanceId, file);
        }
    }, [instanceId, onPhotoChange]);

    const handleFileChange = useCallback((e: React.ChangeEvent<HTMLInputElement>) => {
        const file = e.target.files ? e.target.files[0] : null;
        onPhotoChange(instanceId, file);
    }, [instanceId, onPhotoChange]);

    return (
        <div className="mt-4">
            <label
                className="mx-auto flex w-full max-w-sm cursor-pointer flex-col items-center rounded-md border-2 border-dashed border-line-strong bg-surface p-6 transition hover:border-accent hover:bg-hover has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-accent [&.drag-active]:border-accent [&.drag-active]:bg-hover"
                onDragOver={handleDragOver}
                onDragLeave={handleDragLeave}
                onDrop={handleDrop}
            >
                <input
                    type="file"
                    accept="image/*"
                    capture="environment"
                    className="sr-only"
                    onChange={handleFileChange}
                />
                {photo ? (
                    <div className="relative mx-auto w-full max-w-[200px]">
                        <PhotoPreview file={photo} />
                        <div className="absolute top-1 right-1 flex h-6 w-6 items-center justify-center rounded-full bg-page/70 text-xs text-ink">
                            ✓
                        </div>
                        <div className="mt-2 text-xs text-muted">
                            {t('dashboard.photoReplace', 'Tap to replace photo')}
                        </div>
                    </div>
                ) : (
                    <>
                        <div className="text-[2rem]">📸</div>
                        <div className="font-medium">
                            {t('dashboard.photoTake', 'Tap to take photo or drop image here')}
                        </div>
                        <small className="text-xs text-muted">
                            {t('dashboard.photoRequired', 'Verification required')}
                        </small>
                    </>
                )}
            </label>
        </div>
    );
};

export default PhotoDropzone;
