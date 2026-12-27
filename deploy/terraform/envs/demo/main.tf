terraform {
  required_version = "= 1.17.3"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 6.0"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.6"
    }
  }
}

provider "google" {
  project = var.project_id
  region  = var.region
}

variable "project_id" {
  type = string
}

variable "region" {
  type    = string
  default = "us-central1"
}

variable "zone" {
  type    = string
  default = "us-central1-a"
}

variable "name" {
  type    = string
  default = "aqueduct-demo"
}

module "network" {
  source     = "../../modules/network"
  project_id = var.project_id
  region     = var.region
  name       = var.name
}

module "gke" {
  source     = "../../modules/gke"
  project_id = var.project_id
  zone       = var.zone
  name       = var.name
  network_id = module.network.network_id
  subnet_id  = module.network.subnet_id
}

module "cloudsql" {
  source     = "../../modules/cloudsql"
  project_id = var.project_id
  region     = var.region
  name       = var.name
  network_id = module.network.private_vpc_connection
}

module "secrets" {
  source       = "../../modules/secrets"
  project_id   = var.project_id
  name         = var.name
  database_url = module.cloudsql.database_url
}

output "gke_cluster_name" {
  value = module.gke.cluster_name
}

output "cloudsql_private_ip" {
  value = module.cloudsql.private_ip
}

output "app_service_account_email" {
  value = module.secrets.service_account_email
}
