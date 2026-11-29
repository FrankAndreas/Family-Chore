import React, { useContext } from 'react';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { UserContext } from '../context/UserContext';
import { BUTTON, CARD, PAGE, PAGE_SUBTITLE, PAGE_TITLE } from '../ui';

const NotFoundPage: React.FC = () => {
    const { t } = useTranslation();
    const navigate = useNavigate();
    // The app's user, not the dashboard layout's: an unknown address shows this page outside the layout (it crashed
    // there, reading the layout's context)
    const currentUser = useContext(UserContext)?.currentUser;

    const goHome = () => {
        if (currentUser?.role?.name === 'Admin') {
            navigate('/admin');
        } else {
            navigate('/dashboard');
        }
    };

    return (
        <main className={`${PAGE} flex min-h-[80vh] items-center justify-center`}>
            <div className={`${CARD} w-full max-w-[500px] px-8 py-12 text-center`}>
                <div className="mb-8 animate-[float_3s_ease-in-out_infinite] text-[5rem]" aria-hidden="true">🗺️</div>
                <h1 className={PAGE_TITLE}>{t('common.not_found_title', '404 - Page Not Found')}</h1>
                <p className={PAGE_SUBTITLE}>
                    {t('common.not_found_desc', "Oops! It looks like you've wandered off the map. This page doesn't exist.")}
                </p>
                <div className="mt-8">
                    <button className={BUTTON} onClick={goHome}>
                        {t('common.back_to_home', 'Take Me Home 🏠')}
                    </button>
                </div>
            </div>
        </main>
    );
};

export default NotFoundPage;
