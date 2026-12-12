// SPDX-FileCopyrightText: 2018-2023 UnionTech Software Technology Co., Ltd.
//
// SPDX-License-Identifier: LGPL-3.0-or-later

#pragma once

#include <DMainWindow>
#include "ipc/deepinid_interface.h"
#include <QDBusContext>
#include <QLabel>
#include <QPushButton>

namespace ddc
{

class LoginWindow : public Dtk::Widget::DMainWindow, protected QDBusContext
{
    Q_OBJECT
    Q_CLASSINFO("D-Bus Interface", "com.deepin.deepinid.Client")

public:
    explicit LoginWindow(QWidget *parent = nullptr);
    ~LoginWindow() override;

    void setURL(const QString &url);
    void load();

public Q_SLOTS:
    Q_SCRIPTABLE void Register(const QString &clientID,
                               const QString &service,
                               const QString &path,
                               const QString &interface);
    Q_SCRIPTABLE void Authorize(const QString &clientID,
                                const QStringList &scopes,
                                const QString &callback,
                                const QString &state);
    Q_SCRIPTABLE void AuthTerm(const QString &clientID);
    Q_SCRIPTABLE void LoadPage(const QString &pageUrl);

private Q_SLOTS:
    void onUserInfoChanged(const QVariantMap &info);
    void onLoginClicked();
    void onLogoutClicked();

private:
    void refresh();

    DeepinIDInterface *m_daemon = nullptr;
    QLabel *m_status = nullptr;
    QPushButton *m_login = nullptr;
    QPushButton *m_logout = nullptr;
    bool m_loggedIn = false;
};

}
