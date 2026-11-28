import React from 'react';
import { SHIMMER } from '../ui';

// Placeholders while a page loads (themes 2026-11-28: Tailwind with the theme's roles)
const BOX = 'rounded-[var(--app-radius-md)] border border-line bg-hover';

interface SkeletonLoaderProps {
    type?: 'card' | 'text' | 'avatar' | 'title' | 'stat';
    count?: number;
    className?: string;
    style?: React.CSSProperties;
}

export const SkeletonLoader: React.FC<SkeletonLoaderProps> = ({ type = 'text', count = 1, className = '', style }) => {
    const renderSkeleton = (i: number) => {
        switch (type) {
            case 'card':
                return (
                    <div key={i} className={`${BOX} flex flex-col gap-4 p-6 ${className}`} style={style}>
                        <div className={`${SHIMMER} h-6 rounded-md`} style={{ width: '40%' }}></div>
                        <div className={`${SHIMMER} h-4 w-full rounded`}></div>
                        <div className={`${SHIMMER} h-4 rounded`} style={{ width: '80%' }}></div>
                    </div>
                );
            case 'stat':
                return (
                    <div key={i} className={`${BOX} flex items-center gap-6 p-8 ${className}`} style={style}>
                        <div className={`${SHIMMER} h-12 w-12 shrink-0 rounded-full`}></div>
                        <div className="flex-1">
                            <div className={`${SHIMMER} h-6 rounded-md`} style={{ width: '30%' }}></div>
                            <div className={`${SHIMMER} mt-2 h-8 rounded-md`} style={{ width: '50%' }}></div>
                        </div>
                    </div>
                );
            case 'avatar':
                return <div key={i} className={`${SHIMMER} h-12 w-12 shrink-0 rounded-full ${className}`} style={style}></div>;
            case 'title':
                return <div key={i} className={`${SHIMMER} h-6 w-3/5 rounded-md ${className}`} style={style}></div>;
            case 'text':
            default:
                return <div key={i} className={`${SHIMMER} h-4 w-full rounded ${className}`} style={style}></div>;
        }
    };

    return (
        <div className="flex w-full flex-col gap-4" aria-hidden="true" data-testid="skeleton-loader">
            {Array.from({ length: count }, (_, i) => renderSkeleton(i))}
        </div>
    );
};
