package mailer

//go:generate ./templates/mjml-gen.sh templates/src/confirm.mjml templates/compiled/confirm.html
//go:generate ./templates/mjml-gen.sh templates/src/alert.mjml templates/compiled/alert.html
//go:generate ./templates/mjml-gen.sh templates/src/alert-bare.mjml templates/compiled/alert-bare.html
//go:generate ./templates/mjml-gen.sh templates/src/goodbye.mjml templates/compiled/goodbye.html
