// SPDX-FileCopyrightText: 2018-2023 UnionTech Software Technology Co., Ltd.
//
// SPDX-License-Identifier: LGPL-3.0-or-later

#include "login_window.h"

#include <QDBusConnection>
#include <QIcon>
#include <QLabel>
#include <QPushButton>
#include <QVBoxLayout>
#include <QWidget>

#include <DLabel>
#include <DPushButton>
#include <DTitlebar>

namespace ddc
{

namespace {
const char *kService = "com.deepin.sync.Daemon";
const char *kPath = "/com/deepin/deepinid";
const char *kInterface = "com.deepin.deepinid";
}

LoginWindow::LoginWindow(QWidget *parent)
    : Dtk::Widget::DMainWindow(parent)
    , m_daemon(new DeepinIDInterface(kService, kPath, QDBusConnection::sessionBus(), this))
{
    titlebar()->setTitle("星火通行证");
    titlebar()->setIcon(QIcon::fromTheme("deepin-id"));
    titlebar()->setMenuVisible(false);
    setWindowFlags(Qt::Window);
    resize(420, 420);

    auto *central = new QWidget(this);
    auto *layout = new QVBoxLayout(central);
    layout->setContentsMargins(32, 24, 32, 32);
    layout->setSpacing(16);

    auto *icon = new QLabel(central);
    icon->setPixmap(QIcon::fromTheme("deepin-id").pixmap(72, 72));
    icon->setAlignment(Qt::AlignCenter);

    auto *title = new Dtk::Widget::DLabel(central);
    title->setText("Spark Pass");
    title->setAlignment(Qt::AlignCenter);
    QFont titleFont = title->font();
    titleFont.setPointSize(20);
    titleFont.setBold(true);
    title->setFont(titleFont);

    auto *hint = new Dtk::Widget::DLabel(central);
    hint->setText("使用星火通行证登录，在已授权设备之间同步 GXDE 设置。");
    hint->setWordWrap(true);
    hint->setAlignment(Qt::AlignCenter);
    hint->setEnabled(false);

    m_status = new Dtk::Widget::DLabel(central);
    m_status->setAlignment(Qt::AlignCenter);
    m_status->setWordWrap(true);

    m_login = new Dtk::Widget::DPushButton("使用星火通行证登录", central);
    m_logout = new Dtk::Widget::DPushButton("退出登录", central);

    layout->addWidget(icon);
    layout->addWidget(title);
    layout->addWidget(hint);
    layout->addSpacing(8);
    layout->addWidget(m_status);
    layout->addWidget(m_login);
    layout->addWidget(m_logout);
    layout->addStretch(1);

    setCentralWidget(central);

    connect(m_login, &QPushButton::clicked, this, &LoginWindow::onLoginClicked);
    connect(m_logout, &QPushButton::clicked, this, &LoginWindow::onLogoutClicked);

    QDBusConnection::sessionBus().connect(
        kService, kPath, kInterface, "UserInfoChanged", this,
        SLOT(onUserInfoChanged(QVariantMap)));
    QDBusConnection::sessionBus().connect(
        kService, kPath, kInterface, "IsLoginChanged", this,
        SLOT(onUserInfoChanged(QVariantMap)));

    refresh();
}

LoginWindow::~LoginWindow() = default;

void LoginWindow::setURL(const QString &url)
{
    Q_UNUSED(url)
}

void LoginWindow::load()
{
    refresh();
}

void LoginWindow::refresh()
{
    QVariantMap info;
    if (m_daemon->isValid()) {
        info = m_daemon->userInfo();
    }

    const QString username = info.value("Username").toString();
    m_loggedIn = !username.isEmpty();

    if (m_loggedIn) {
        m_status->setText(QString("已登录：%1").arg(username));
        m_login->hide();
        m_logout->show();
        setWindowTitle(QString("星火通行证 - %1").arg(username));
    } else {
        m_status->setText("当前未登录");
        m_login->show();
        m_logout->hide();
        setWindowTitle("星火通行证");
    }
}

void LoginWindow::onUserInfoChanged(const QVariantMap &info)
{
    Q_UNUSED(info)
    refresh();
}

void LoginWindow::onLoginClicked()
{
    if (!m_daemon->isValid()) {
        m_status->setText("同步守护进程未运行，请检查 Spark Pass 同步服务。");
        return;
    }
    m_status->setText("正在等待浏览器授权…");
    m_daemon->Login();
}

void LoginWindow::onLogoutClicked()
{
    if (m_daemon->isValid()) {
        m_daemon->Logout();
    }
    refresh();
}

void LoginWindow::Register(const QString &, const QString &, const QString &, const QString &)
{
}

void LoginWindow::Authorize(const QString &, const QStringList &, const QString &, const QString &)
{
}

void LoginWindow::AuthTerm(const QString &)
{
}

void LoginWindow::LoadPage(const QString &)
{
}

}
