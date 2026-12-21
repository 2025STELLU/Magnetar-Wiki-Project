package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/2025STELLU/MagnetarWiki/internal/account"
	"github.com/2025STELLU/MagnetarWiki/internal/admin"
	"github.com/2025STELLU/MagnetarWiki/internal/admincompat"
	"github.com/2025STELLU/MagnetarWiki/internal/articlepage"
	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/config"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/lang"
	"github.com/2025STELLU/MagnetarWiki/internal/localitem"
	"github.com/2025STELLU/MagnetarWiki/internal/mail"
	"github.com/2025STELLU/MagnetarWiki/internal/paths"
	"github.com/2025STELLU/MagnetarWiki/internal/proxyheader"
	"github.com/2025STELLU/MagnetarWiki/internal/roles"
	"github.com/2025STELLU/MagnetarWiki/internal/session"
	"github.com/2025STELLU/MagnetarWiki/internal/shell"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/static"
	"github.com/2025STELLU/MagnetarWiki/internal/token"
	"github.com/2025STELLU/MagnetarWiki/internal/update"
	"github.com/2025STELLU/MagnetarWiki/internal/userpage"
	"github.com/2025STELLU/MagnetarWiki/internal/webapi"
	"github.com/2025STELLU/MagnetarWiki/internal/wikidotclient"
)

type pageStack struct {
	articles             http.Handler
	code                 http.Handler
	html                 http.Handler
	theme                http.Handler
	moduleAPI            http.Handler
	preview              http.Handler
	profile              http.Handler
	profileForm          http.Handler
	blog                 http.Handler
	reactivePages        http.Handler
	notifyAPI            http.Handler
	subscribeAPI         http.Handler
	messageAPI           http.Handler
	chatAPI              http.Handler
	userAPI              http.Handler
	adminAPI             http.Handler
	consoleAPI           http.Handler
	consoleRolesAPI      http.Handler
	consoleSiteAPI       http.Handler
	consoleReportsAPI    http.Handler
	consolePagesAPI      http.Handler
	consoleTagsAPI       http.Handler
	consolePageCatsAPI   http.Handler
	consoleForumAPI      http.Handler
	consoleForumPostsAPI http.Handler
	consoleTicketsAPI    http.Handler
	consoleInvitesAPI    http.Handler
	consoleAdminLogAPI   http.Handler
	consoleUpdatesAPI    http.Handler
	consoleThemesAPI     http.Handler
	checkinAPI           http.Handler
	login                http.Handler
	logout               http.Handler
	signup               http.Handler
	accept               http.Handler
	reset                http.Handler
	tickets              http.Handler
	emailLinks           http.Handler
	settings             http.Handler
	adminPages           http.Handler
	allArticles          http.Handler
	favesAPI             http.Handler
	worksAPI             http.Handler
	worksReader          http.Handler
	ownRowsAPI           http.Handler
	articleAPI           http.Handler
	fileAPI              http.Handler
	systemMissing        http.Handler
	unresolved           http.Handler
	close                func()
}

type limits struct {
	soft int64
	hard int64
}

func newPageStack(conn *db.DB, p *paths.Paths, assets fs.FS, next http.Handler, trust *proxyheader.Trust, size limits, sidecar, secret string, cfg config.File, board *update.Board, log *slog.Logger) (*pageStack, error) {
	subsiteBase, err := configuredSubsiteBase(cfg.Server)
	if err != nil {
		return nil, err
	}
	filesDomain, err := configuredFilesDomain(cfg.Server)
	if err != nil {
		return nil, err
	}
	raw, closeRaw, err := newRenderer(sidecar)
	if err != nil {
		return nil, err
	}
	engine, closeEngine, err := withRenderCache(raw, conn, log)
	if err != nil {
		closeRaw()
		return nil, err
	}
	closeEngine = chain(closeEngine, closeRaw)
	bundle, err := i18n.Load(p.Locales())
	if err != nil {
		closeEngine()
		return nil, err
	}
	if loc := bundle.Localizer(""); loc != nil {
		mail.Labels.OpenLink = loc.T("mail.open-link")
		mail.Labels.Footer = loc.T("mail.footer")
	}
	icons := roles.FileIcons(p.Files())
	board.Bundle = bundle

	pages := articlepage.New(articlepage.Deps{
		DB:          conn,
		Engine:      engine,
		Bundle:      bundle,
		Icons:       icons,
		Assets:      static.NewAssets(assets),
		GoogleTagID: envOr(envGoogleTag, cfg.Analytics.GoogleTagID),
		Log:         log,
	})
	items := localitem.Deps{DB: conn, Engine: engine, Bundle: bundle, Icons: icons, Log: log}
	mailStatus := webapi.ConsoleMailDisabled
	sender, mailErr := mail.Open(mailConfig(cfg.Mail))
	if mailErr != nil {
		log.Warn("outbound email disabled: invalid SMTP configuration", "err", mailErr)
		sender = &mail.Console{Log: log}
		mailStatus = webapi.ConsoleMailInvalid
	} else if mail.Ready(sender) {
		mailStatus = webapi.ConsoleMailTLSConfigured
	}
	api := webapi.Deps{ThemeAssets: static.NewAssets(assets), DB: conn, Trust: trust, Engine: engine, Bundle: bundle, Icons: icons, PlatformMailStatus: mailStatus, Mail: sender,
		Tokens: token.Generator{Secret: secret},
		Files:  p.Files(), SoftLimit: size.soft, HardLimit: size.hard, Log: log, SubsiteBase: subsiteBase, FilesDomain: filesDomain}

	profiles := userpage.Deps{
		DB: conn, Engine: engine, Bundle: bundle, Icons: icons,
		Assets: static.NewAssets(assets), Files: p.Files(), Log: log, SubsiteBase: subsiteBase,
	}

	stack := &pageStack{
		articles:             pages,
		code:                 localitem.NewCode(items),
		html:                 localitem.NewHTML(items),
		theme:                localitem.NewTheme(items),
		moduleAPI:            webapi.New(api, next),
		preview:              webapi.NewPreview(api),
		articleAPI:           webapi.NewArticles(api, next),
		allArticles:          webapi.NewAllArticles(api, next),
		fileAPI:              webapi.NewFileItems(api, next),
		profile:              userpage.New(profiles),
		profileForm:          userpage.NewEdit(profiles),
		blog:                 userpage.NewBlog(profiles),
		reactivePages:        userpage.NewReactive(profiles),
		notifyAPI:            webapi.NewNotifications(api, next),
		subscribeAPI:         webapi.NewSubscriptions(api, next),
		messageAPI:           webapi.NewMessages(api, next),
		userAPI:              webapi.NewUsers(api, next),
		adminAPI:             webapi.NewAdmin(api, next),
		consoleAPI:           webapi.NewConsole(api, next),
		consoleRolesAPI:      webapi.NewConsoleRoles(api, next),
		consoleSiteAPI:       webapi.NewConsoleSite(api, next),
		consoleReportsAPI:    webapi.NewConsoleReports(api, next),
		consolePagesAPI:      webapi.NewConsolePages(api, next),
		consoleTagsAPI:       webapi.NewConsoleTags(api, next),
		consolePageCatsAPI:   webapi.NewConsolePageCats(api, next),
		consoleForumAPI:      webapi.NewConsoleForum(api, next),
		consoleForumPostsAPI: webapi.NewConsoleForumPosts(api, next),
		consoleTicketsAPI:    webapi.NewConsoleTickets(api, next),
		consoleInvitesAPI:    webapi.NewConsoleInvites(api, next),
		consoleAdminLogAPI:   webapi.NewConsoleAdminLog(api, next),
		consoleUpdatesAPI:    webapi.NewConsoleUpdates(api, board, next),
		consoleThemesAPI:     webapi.NewConsoleThemes(api, next),
		checkinAPI:           webapi.NewCheckin(api, next),
		login:                next,
		logout:               next,
		signup:               next,
		accept:               next,
		reset:                next,
		tickets:              next,
		emailLinks:           next,
		settings:             next,
		adminPages:           next,
		favesAPI:             webapi.NewFavourites(api, next),
		worksAPI:             webapi.NewWorks(api, next),
		worksReader:          http.HandlerFunc(webapi.NewWorks(api, next).Reader),
		ownRowsAPI:           webapi.NewOwnRows(api, next),
		close:                closeEngine,
		unresolved:           site.NewUnresolved(bundle, static.NewAssets(assets)),
	}
	store := session.New(secret)
	verifier, err := claimVerifier(conn, p, cfg.Wikidot, bundle, log)
	if err != nil {
		return nil, err
	}
	accounts := account.Deps{
		DB: conn, Sessions: store, Engine: engine, Icons: icons, Bundle: bundle,
		Tokens:   token.Generator{Secret: secret},
		Verifier: verifier,
		Mail:     sender,
		Assets:   static.NewAssets(assets), Trust: trust, Log: log,
		CookieDomain: subsiteBase,
	}
	stack.login = account.NewLogin(accounts)
	stack.logout = account.NewLogout(accounts)
	stack.signup = account.NewSignup(accounts)
	stack.accept = account.NewAccept(accounts)
	stack.reset = account.NewReset(accounts)
	stack.tickets = account.NewTickets(accounts)
	stack.emailLinks = account.NewEmail(accounts)
	stack.settings = account.NewSettings(accounts)

	if cfg.Server.AdminConsoleRedirect {
		stack.adminPages = admincompat.New(next)
		log.Info("legacy admin redirects enabled", "setting", "server.admin_console_redirect")
	} else {
		adminPages, err := admin.New(admin.Deps{
			DB: conn, Bundle: bundle, Assets: static.NewAssets(assets), Files: p.Files(),
			Tokens: token.Generator{Secret: secret}, Articles: stack.articleAPI,
			Mail: sender, Trust: trust, Updates: board, Log: log, SubsiteBase: subsiteBase,
		}, next)
		if err != nil {
			return nil, err
		}
		stack.adminPages = adminPages
	}

	resolver := auth.NewResolver(store, conn, conn, log)
	stack.chatAPI = webapi.NewChat(api, resolver.BrowserSessionUser, next)
	negotiate := lang.Middleware(bundle)
	resolved := func(h http.Handler) http.Handler { return resolver.Middleware(negotiate(h)) }
	stack.login = resolved(stack.login)
	stack.logout = resolved(stack.logout)
	stack.signup = resolved(stack.signup)
	stack.accept = resolved(stack.accept)
	stack.reset = resolved(stack.reset)
	stack.tickets = resolved(stack.tickets)
	stack.emailLinks = resolved(stack.emailLinks)
	stack.settings = resolved(stack.settings)
	stack.adminPages = resolved(stack.adminPages)
	stack.articleAPI = resolved(stack.articleAPI)
	stack.allArticles = resolved(stack.allArticles)
	stack.fileAPI = resolved(stack.fileAPI)
	stack.code = resolved(stack.code)
	stack.html = resolved(stack.html)
	stack.theme = resolved(stack.theme)
	stack.moduleAPI = resolved(stack.moduleAPI)
	stack.preview = resolved(stack.preview)
	stack.profile = resolved(stack.profile)
	stack.profileForm = resolved(stack.profileForm)
	stack.blog = resolved(stack.blog)
	stack.reactivePages = resolved(stack.reactivePages)
	stack.notifyAPI = resolved(stack.notifyAPI)
	stack.subscribeAPI = resolved(stack.subscribeAPI)
	stack.messageAPI = resolved(stack.messageAPI)
	stack.chatAPI = resolved(stack.chatAPI)
	stack.userAPI = resolved(stack.userAPI)
	stack.adminAPI = resolved(stack.adminAPI)
	stack.consoleAPI = resolved(stack.consoleAPI)
	stack.consoleRolesAPI = resolved(stack.consoleRolesAPI)
	stack.consoleSiteAPI = resolved(stack.consoleSiteAPI)
	stack.consoleReportsAPI = resolved(stack.consoleReportsAPI)
	stack.consolePagesAPI = resolved(stack.consolePagesAPI)
	stack.consoleTagsAPI = resolved(stack.consoleTagsAPI)
	stack.consolePageCatsAPI = resolved(stack.consolePageCatsAPI)
	stack.consoleForumAPI = resolved(stack.consoleForumAPI)
	stack.consoleForumPostsAPI = resolved(stack.consoleForumPostsAPI)
	stack.consoleTicketsAPI = resolved(stack.consoleTicketsAPI)
	stack.consoleInvitesAPI = resolved(stack.consoleInvitesAPI)
	stack.consoleAdminLogAPI = resolved(stack.consoleAdminLogAPI)
	stack.consoleUpdatesAPI = resolved(stack.consoleUpdatesAPI)
	stack.consoleThemesAPI = resolved(stack.consoleThemesAPI)
	stack.checkinAPI = resolved(stack.checkinAPI)
	stack.favesAPI = resolved(stack.favesAPI)
	stack.worksAPI = resolved(stack.worksAPI)
	stack.worksReader = resolved(stack.worksReader)
	stack.ownRowsAPI = resolved(stack.ownRowsAPI)
	stack.articles = resolved(stack.articles)
	stack.systemMissing = resolved(shell.SystemNotFound(bundle, static.NewAssets(assets)))
	return stack, nil
}

const envSubsiteBase = "MAGNETAR_SUBSITE_BASE"

func configuredSubsiteBase(server config.Server) (string, error) {
	base := strings.ToLower(strings.TrimSpace(envOr(envSubsiteBase, server.SubsiteBase)))
	if base != "" && !site.ValidSubdomainBase(base) {
		return "", fmt.Errorf("invalid subsite base %q: set server.subsite_base or %s to a hostname without a port", base, envSubsiteBase)
	}
	return base, nil
}

const envFilesDomain = "MAGNETAR_FILES_DOMAIN"

func configuredFilesDomain(server config.Server) (string, error) {
	host := strings.ToLower(strings.TrimSpace(envOr(envFilesDomain, server.FilesDomain)))
	if host != "" && !site.ValidSubdomainBase(host) {
		return "", fmt.Errorf("invalid files domain %q: set server.files_domain or %s to a hostname without a port", host, envFilesDomain)
	}
	return host, nil
}

func claimVerifier(conn *db.DB, p *paths.Paths, file config.Wikidot, bundle *i18n.Bundle, log *slog.Logger) (account.Verifier, error) {
	username := envOr(envWikidotUser, file.Username)
	if username == "" {
		return account.NewVerifier(), nil
	}
	password := envOr(envWikidotPassword, file.Password)
	if password == "" {
		path := filepath.Join(p.Secrets(), wikidotPasswordFile)
		raw, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		password = strings.TrimSpace(string(raw))
	}
	if password == "" {
		return nil, fmt.Errorf("wikidot.username is set in magnetar.toml but no password is: set wikidot.password, %s, or put it in %s",
			envWikidotPassword, filepath.Join(p.Secrets(), wikidotPasswordFile))
	}
	if file.MessageBody != "" && !strings.Contains(file.MessageBody, "{code}") {
		return nil, errors.New("wikidot.message_body in magnetar.toml has no {code} in it")
	}
	client := wikidotclient.New(wikidotclient.DefaultBase, username, password)
	verifier := account.NewLocalVerifier(conn, client, bundle, log)
	verifier.Subject = file.MessageSubject
	verifier.Body = file.MessageBody
	return verifier, nil
}

func mailConfig(file config.Mail) mail.Config {
	if envOr(envMailEngine, file.Engine) == config.EngineConsole {
		return mail.Config{}
	}
	filePort := ""
	if file.Port > 0 {
		filePort = strconv.Itoa(file.Port)
	}
	port := envOr(envMailPort, filePort)
	implicit := switchSetting(envMailImplicit, file.ImplicitTLS)
	if port == "" {
		port = defaultMailPort
		if implicit {
			port = implicitTLSPort
		}
	}
	implicit = implicit || port == implicitTLSPort
	// STARTTLS is the default. Only an explicit false can choose plaintext
	// for an existing anonymous relay; it cannot enable account verification.
	startTLS := true
	if file.UseTLS != nil {
		startTLS = *file.UseTLS
	}
	if value := os.Getenv(envMailTLS); value != "" {
		startTLS = value != "false"
	}
	password, passwordFile := file.Password, file.PasswordFile
	envPassword, envPasswordFile := os.Getenv(envMailPassword), os.Getenv(envMailPasswordFile)
	if envPassword != "" || envPasswordFile != "" {
		password, passwordFile = envPassword, envPasswordFile
	}
	return mail.Config{
		Host:         envOr(envMailHost, file.Host),
		Port:         port,
		Username:     envOr(envMailUser, file.Username),
		Password:     password,
		PasswordFile: passwordFile,
		UseTLS:       startTLS || implicit,
		Implicit:     implicit,
		From:         envOr(envMailFrom, file.From),
	}
}

func switchSetting(env string, file *bool) bool {
	if value := os.Getenv(env); value != "" {
		return value == "true"
	}
	return file != nil && *file
}

const (
	implicitTLSPort = "465"
	defaultMailPort = "587"
)
