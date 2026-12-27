variable "project_id" {
  type = string
}

variable "name" {
  type = string
}

variable "database_url" {
  type      = string
  sensitive = true
}

variable "k8s_namespace" {
  type    = string
  default = "aqueduct"
}

variable "k8s_service_account" {
  type    = string
  default = "aqueduct"
}

resource "google_service_account" "app" {
  account_id   = "${var.name}-app"
  display_name = "Aqueduct runtime service account"
  project      = var.project_id
}

resource "google_service_account_iam_member" "workload_identity" {
  service_account_id = google_service_account.app.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "serviceAccount:${var.project_id}.svc.id.goog[${var.k8s_namespace}/${var.k8s_service_account}]"
}

resource "google_secret_manager_secret" "database_url" {
  secret_id = "${var.name}-database-url"
  project   = var.project_id
  replication {
    auto {}
  }
}

resource "google_secret_manager_secret_version" "database_url" {
  secret      = google_secret_manager_secret.database_url.id
  secret_data = var.database_url
}

resource "google_secret_manager_secret_iam_member" "database_url_accessor" {
  secret_id = google_secret_manager_secret.database_url.id
  project   = var.project_id
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.app.email}"
}

output "service_account_email" {
  value = google_service_account.app.email
}

output "database_url_secret_id" {
  value = google_secret_manager_secret.database_url.secret_id
}
