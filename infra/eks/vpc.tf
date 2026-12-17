# 2 AZs x (public /24, private /20, database /24).
#
# public   : load balancers (+ nodes when enable_nat_gateway = false)
# private  : EKS nodes and pods (VPC CNI gives pods VPC IPs, hence the /20s)
# database : RDS only, no route to the internet

module "vpc" {
  source  = "terraform-aws-modules/vpc/aws"
  version = "6.9.0"

  name = var.cluster_name
  cidr = var.vpc_cidr
  azs  = local.azs

  private_subnets  = [for i, _ in local.azs : cidrsubnet(var.vpc_cidr, 4, i)]      # 10.20.0.0/20, 10.20.16.0/20
  public_subnets   = [for i, _ in local.azs : cidrsubnet(var.vpc_cidr, 8, 48 + i)] # 10.20.48.0/24, 10.20.49.0/24
  database_subnets = [for i, _ in local.azs : cidrsubnet(var.vpc_cidr, 8, 52 + i)] # 10.20.52.0/24, 10.20.53.0/24

  create_database_subnet_group = true

  # One NAT for the whole VPC: not AZ-redundant, but ~half the cost of one per AZ.
  enable_nat_gateway = var.enable_nat_gateway
  single_nat_gateway = true

  # Only needed when nodes live in the public subnets (no NAT).
  map_public_ip_on_launch = !var.enable_nat_gateway

  enable_dns_hostnames = true
  enable_dns_support   = true

  # Subnet discovery for the AWS Load Balancer Controller.
  public_subnet_tags = {
    "kubernetes.io/role/elb" = 1
  }

  private_subnet_tags = {
    "kubernetes.io/role/internal-elb" = 1
  }
}
