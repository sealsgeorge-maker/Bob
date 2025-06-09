#!/bin/bash
# Startup script for Kubernetes development environment

# Set colors for output
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

echo -e "${GREEN}Starting development environment setup...${NC}"

# Always start Docker daemon to ensure it's running
echo -e "${YELLOW}Starting Docker daemon...${NC}"
sudo dockerd > /tmp/docker.log 2>&1 &

# Wait for Docker to be fully operational
echo -e "${YELLOW}Waiting for Docker to be ready...${NC}"
timeout=30
count=0
while ! docker info &>/dev/null && [ $count -lt $timeout ]; do
    sleep 1
    count=$((count+1))
done

if [ $count -lt $timeout ]; then
    echo -e "${GREEN}Docker daemon is running${NC}"
else
    echo -e "${YELLOW}Docker startup timed out. Check logs in /tmp/docker.log${NC}"
    exit 1
fi

echo ""
echo -e "${GREEN}Development environment setup complete!${NC}"
echo -e "${YELLOW}Tips:${NC}"
echo -e "  - Run ${GREEN}kubectl get pods -A${NC} to see system pods"
echo -e "  - To stop Docker: ${GREEN}sudo kill \$(pidof dockerd)${NC}"
echo ""
echo -e "${GREEN}Happy coding!${NC}"
