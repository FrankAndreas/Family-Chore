import React from 'react';
import { useTranslation } from 'react-i18next';


interface TimeRangeOption {
    label: string;
    value: number;
}

interface TimeRangeSelectorProps {
    selectedDays: number;
    onChange: (days: number) => void;
}

const TimeRangeSelector: React.FC<TimeRangeSelectorProps> = ({ selectedDays, onChange }) => {
    const { t } = useTranslation();

    const options: TimeRangeOption[] = [
        { label: t('analytics.range_7d', '7d'), value: 7 },
        { label: t('analytics.range_14d', '14d'), value: 14 },
        { label: t('analytics.range_30d', '30d'), value: 30 },
        { label: t('analytics.range_60d', '60d'), value: 60 },
        { label: t('analytics.range_90d', '90d'), value: 90 },
    ];

    return (
        <div className="flex flex-wrap items-center gap-3 max-[480px]:flex-col max-[480px]:items-start">
            <span className="text-[0.85rem] font-medium whitespace-nowrap text-muted">
                🕐 {t('analytics.time_range', 'Time Range')}
            </span>
            <div className="flex gap-1 rounded-control border border-line bg-hover p-[3px]">
                {options.map((opt) => (
                    <button
                        key={opt.value}
                        aria-pressed={selectedDays === opt.value}
                        className={`cursor-pointer rounded-md border-0 px-3.5 py-1 text-[0.8rem] transition-colors max-[480px]:px-2.5 max-[480px]:text-xs ${selectedDays === opt.value ? 'bg-accent/25 font-semibold text-accent hover:bg-accent/35' : 'bg-transparent font-medium text-muted hover:bg-hover hover:text-ink'}`}
                        onClick={() => onChange(opt.value)}
                    >
                        {opt.label}
                    </button>
                ))}
            </div>
        </div>
    );
};

export default TimeRangeSelector;
